package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/dstowell/bazel-agent/internal/llm"
	"github.com/dstowell/bazel-agent/internal/recorder"
)

// BazelConfig governs how the harness invokes bazel. The model proposes a
// command and arguments; the harness validates the command against an
// allowlist, forbids dangerous flags, appends the flags it wants to enforce,
// and runs bazel itself. The model never gets a shell.
type BazelConfig struct {
	// Bin is the bazel binary (default "bazel", i.e. bazelisk on PATH).
	Bin string
	// AllowedCommands is the set of bazel commands the model may run.
	AllowedCommands map[string]bool
	// ForcedArgs are appended to every invocation (e.g. --color=no).
	ForcedArgs []string
	// MaxOutputBytes caps how much captured output is returned to the model;
	// the full output is always written to the run's bazel-logs.
	MaxOutputBytes int
}

// DefaultBazelConfig returns a conservative configuration: a read/build/test
// command allowlist and noise-reducing forced flags.
func DefaultBazelConfig() BazelConfig {
	return BazelConfig{
		Bin: "bazel",
		AllowedCommands: map[string]bool{
			"build":    true,
			"test":     true,
			"query":    true,
			"cquery":   true,
			"aquery":   true,
			"run":      true,
			"coverage": true,
			"info":     true,
			"version":  true,
		},
		// --color=no and --noshow_progress keep the captured logs clean and
		// deterministic; --keep_going surfaces more failures per invocation.
		ForcedArgs:     []string{"--color=no", "--noshow_progress"},
		MaxOutputBytes: 24 * 1024,
	}
}

// forbiddenFlag reports whether a model-supplied argument is disallowed. We
// reject anything that could subvert harness control: startup options that
// move the output base, shell escapes via --run_under, etc.
func forbiddenFlag(arg string) bool {
	forbidden := []string{
		"--output_base", "--output_user_root", "--server_javabase",
		"--run_under", "--script_path", "--bazelrc",
	}
	for _, f := range forbidden {
		if arg == f || strings.HasPrefix(arg, f+"=") {
			return true
		}
	}
	return false
}

func bazelTool() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name: "bazel",
			Description: "Run a bazel command in the workspace. You supply the command (e.g. build, test, query) and its arguments (targets and flags); the harness adds its own flags and runs bazel. Output is captured; a tail is returned. Disallowed: clean, shutdown, and flags that relocate the output base or run arbitrary programs.",
			InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "command": {"type": "string", "description": "The bazel command: build, test, query, cquery, aquery, run, coverage, info, or version."},
    "args": {"type": "array", "items": {"type": "string"}, "description": "Targets and flags, each as a separate array element (e.g. [\"//cmd/agent:agent\", \"--test_output=errors\"])."}
  },
  "required": ["command"]
}`),
		},
		Handler: handleBazel,
	}
}

func handleBazel(ctx context.Context, env *Env, input json.RawMessage) Result {
	var args struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return errResult("invalid arguments: %v", err)
	}
	cfg := env.Bazel
	if !cfg.AllowedCommands[args.Command] {
		return errResult("bazel command %q is not allowed; permitted: %s", args.Command, allowedList(cfg))
	}
	for _, a := range args.Args {
		if forbiddenFlag(a) {
			return errResult("flag %q is not allowed (harness controls the output base and execution wrapper)", a)
		}
	}

	argv := append([]string{cfg.Bin, args.Command}, args.Args...)
	argv = append(argv, cfg.ForcedArgs...)

	seq, stdoutPath, stderrPath := env.Rec.CaptureBazelOutput()
	stdoutFile, err := os.Create(stdoutPath)
	if err != nil {
		return errResult("create stdout log: %v", err)
	}
	defer stdoutFile.Close()
	stderrFile, err := os.Create(stderrPath)
	if err != nil {
		return errResult("create stderr log: %v", err)
	}
	defer stderrFile.Close()

	// Capture to file and to an in-memory tail simultaneously.
	var outTail, errTail tailBuffer
	outTail.max, errTail.max = cfg.MaxOutputBytes, cfg.MaxOutputBytes

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = env.WS.Dir
	cmd.Stdout = io.MultiWriter(stdoutFile, &outTail)
	cmd.Stderr = io.MultiWriter(stderrFile, &errTail)

	start := time.Now()
	runErr := cmd.Run()
	dur := time.Since(start)

	exitCode := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}

	env.Rec.RecordBazel(recorder.BazelInvocation{
		Seq: seq, Argv: argv, ExitCode: exitCode,
		DurationMS: dur.Milliseconds(), StdoutRef: stdoutPath, StderrRef: stderrPath,
	})

	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\nexit=%d duration=%s\n", strings.Join(argv, " "), exitCode, dur.Round(time.Millisecond))
	if s := outTail.String(); s != "" {
		fmt.Fprintf(&b, "\n--- stdout (tail) ---\n%s", s)
	}
	if s := errTail.String(); s != "" {
		fmt.Fprintf(&b, "\n--- stderr (tail) ---\n%s", s)
	}
	return Result{Content: b.String(), IsError: exitCode != 0}
}

func allowedList(cfg BazelConfig) string {
	var names []string
	for k := range cfg.AllowedCommands {
		names = append(names, k)
	}
	return strings.Join(names, ", ")
}
