// Command agent is the bazel-agent harness entrypoint. It runs a headless
// coding agent against a target git repository, recording a full audit trail:
// a git worktree/branch (one commit per edit), an agent trace, and a bazel
// invocation log. See docs/architecture.md.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dstowell/bazel-agent/internal/agent"
	"github.com/dstowell/bazel-agent/internal/llm"
	"github.com/dstowell/bazel-agent/internal/recorder"
	"github.com/dstowell/bazel-agent/internal/tools"
	"github.com/dstowell/bazel-agent/internal/workspace"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "agent:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		provider  = flag.String("provider", "fireworks", "LLM provider: anthropic, fireworks, openai")
		model     = flag.String("model", "accounts/fireworks/models/kimi-k2p7-code", "model id")
		repo      = flag.String("repo", "", "path to the target git repository (required)")
		base      = flag.String("base", "HEAD", "base ref to branch the run worktree from")
		runsDir   = flag.String("runs-dir", defaultRunsDir(), "directory for run artifacts (kept outside the target repo)")
		maxTurns  = flag.Int("max-turns", 40, "maximum agent turns")
		maxTokens = flag.Int("max-tokens", 8192, "max output tokens per turn")
		taskFile  = flag.String("task-file", "", "read the task from this file instead of arguments")
		system    = flag.String("system", "", "override the system prompt")
	)
	flag.Parse()

	if *repo == "" {
		return fmt.Errorf("-repo is required (path to the target git repository)")
	}
	task, err := readTask(*taskFile, flag.Args())
	if err != nil {
		return err
	}

	p, err := llm.New(*provider)
	if err != nil {
		return err
	}

	runID := newRunID()
	runDir := filepath.Join(*runsDir, runID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}
	wtDir := filepath.Join(runDir, "worktree")
	branch := "agent/" + runID

	ctx := context.Background()
	ws, err := workspace.Add(ctx, *repo, wtDir, branch, *base)
	if err != nil {
		return err
	}
	baseCommit, _ := ws.Head(ctx)

	rec, err := recorder.New(runDir, func() string {
		h, _ := ws.Head(ctx)
		return h
	})
	if err != nil {
		return err
	}
	defer rec.Close()

	meta := map[string]any{
		"run_id":      runID,
		"started_at":  time.Now().UTC().Format(time.RFC3339),
		"provider":    *provider,
		"model":       *model,
		"repo":        ws.Repo,
		"base_ref":    *base,
		"base_commit": baseCommit,
		"branch":      branch,
		"worktree":    wtDir,
		"task":        task,
	}
	if err := writeJSON(filepath.Join(runDir, "meta.json"), meta); err != nil {
		return err
	}

	env := &tools.Env{WS: ws, Rec: rec, Bazel: tools.DefaultBazelConfig()}
	reg := tools.NewRegistry(env)

	fmt.Printf("run:      %s\n", runID)
	fmt.Printf("repo:     %s\n", ws.Repo)
	fmt.Printf("branch:   %s (from %s)\n", branch, shortHash(baseCommit))
	fmt.Printf("worktree: %s\n", wtDir)
	fmt.Printf("model:    %s via %s\n\n", *model, *provider)

	res, runErr := agent.Run(ctx, agent.Config{
		Provider:  p,
		Model:     *model,
		System:    *system,
		Registry:  reg,
		Rec:       rec,
		MaxTurns:  *maxTurns,
		MaxTokens: *maxTokens,
	}, task)

	head, _ := ws.Head(ctx)
	if res != nil {
		fmt.Printf("\n--- run complete ---\n")
		fmt.Printf("turns:  %d   stop: %s\n", res.Turns, res.StopReason)
		fmt.Printf("tokens: in=%d out=%d\n", res.InputTokens, res.OutputToks)
		fmt.Printf("head:   %s (base %s)\n", shortHash(head), shortHash(baseCommit))
		fmt.Printf("trace:  %s\n", filepath.Join(runDir, "trace.jsonl"))
		if res.FinalText != "" {
			fmt.Printf("\n%s\n", res.FinalText)
		}
	}
	return runErr
}

func readTask(taskFile string, args []string) (string, error) {
	if taskFile != "" {
		b, err := os.ReadFile(taskFile)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	if len(args) > 0 {
		return strings.Join(args, " "), nil
	}
	// Fall back to stdin if piped.
	info, _ := os.Stdin.Stat()
	if info.Mode()&os.ModeCharDevice == 0 {
		b, _ := io.ReadAll(os.Stdin)
		if s := strings.TrimSpace(string(b)); s != "" {
			return s, nil
		}
	}
	return "", fmt.Errorf("no task provided (pass as arguments, -task-file, or stdin)")
}

func defaultRunsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "runs"
	}
	return filepath.Join(home, ".bazel-agent", "runs")
}

func newRunID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
