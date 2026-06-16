// Package agent implements the tool-use loop that ties the LLM, the tool
// registry, and the recorder together. The loop is provider-agnostic: it
// speaks only the neutral llm types.
package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/dstowell/bazel-agent/internal/llm"
	"github.com/dstowell/bazel-agent/internal/recorder"
	"github.com/dstowell/bazel-agent/internal/tools"
)

// DefaultSystemPrompt describes the agent's role and operating discipline.
const DefaultSystemPrompt = `You are a headless software engineering agent working inside a single git worktree.

You have exactly these tools: read_file, grep, write_file, edit_file, and bazel.
There is no shell. You cannot run arbitrary programs; build, test, and query
the project only through the bazel tool.

Discipline:
- Every write_file and edit_file is committed to git automatically. There are
  no resets; mistakes are corrected by making further edits (which become new
  commits).
- Use bazel build / bazel test to verify your work. Read the captured output.
- Work autonomously toward the task. When the task is complete and verified,
  stop and give a short final summary of what you changed and how you verified
  it. Do not ask the user questions; make reasonable decisions and proceed.`

// Config configures a run of the loop.
type Config struct {
	Provider     llm.Provider
	Model        string
	System       string
	Registry     *tools.Registry
	Rec          *recorder.Recorder
	MaxTurns     int
	MaxTokens    int
}

// Result summarizes a completed run.
type Result struct {
	Turns       int
	StopReason  string
	FinalText   string
	InputTokens int
	OutputToks  int
}

// Run drives the loop until the model stops requesting tools, an error occurs,
// or MaxTurns is reached.
func Run(ctx context.Context, cfg Config, task string) (*Result, error) {
	system := cfg.System
	if system == "" {
		system = DefaultSystemPrompt
	}

	messages := []llm.Message{
		{Role: llm.RoleUser, Content: []llm.Block{{Type: llm.BlockText, Text: task}}},
	}
	cfg.Rec.Emit(recorder.Event{Type: recorder.EventPrompt, Text: task})

	res := &Result{}
	for turn := 1; turn <= cfg.MaxTurns; turn++ {
		res.Turns = turn
		resp, err := cfg.Provider.Complete(ctx, llm.Request{
			Model:     cfg.Model,
			System:    system,
			Messages:  messages,
			Tools:     cfg.Registry.Defs(),
			MaxTokens: cfg.MaxTokens,
		})
		if err != nil {
			cfg.Rec.Emit(recorder.Event{Type: recorder.EventError, Text: err.Error()})
			return res, fmt.Errorf("turn %d: %w", turn, err)
		}

		res.StopReason = resp.StopReason
		res.InputTokens += resp.Usage.InputTokens
		res.OutputToks += resp.Usage.OutputTokens
		cfg.Rec.Emit(recorder.Event{
			Type: recorder.EventUsage,
			Usage: &recorder.UsageRecord{
				Model:            resp.Model,
				InputTokens:      resp.Usage.InputTokens,
				OutputTokens:     resp.Usage.OutputTokens,
				CacheReadTokens:  resp.Usage.CacheReadTokens,
				CacheWriteTokens: resp.Usage.CacheWriteTokens,
			},
		})

		// Record assistant output and remember the latest text as the summary.
		for _, b := range resp.Content {
			switch b.Type {
			case llm.BlockText:
				cfg.Rec.Emit(recorder.Event{Type: recorder.EventAssistant, Text: b.Text})
				res.FinalText = b.Text
			case llm.BlockThinking:
				cfg.Rec.Emit(recorder.Event{Type: recorder.EventThinking, Text: b.Text})
			case llm.BlockToolUse:
				cfg.Rec.Emit(recorder.Event{Type: recorder.EventToolUse, Name: b.Name, Input: b.Input})
			}
		}
		messages = append(messages, llm.Message{Role: llm.RoleAssistant, Content: resp.Content})

		toolUses := resp.ToolUses()
		if len(toolUses) == 0 {
			// No tools requested: the model is done.
			cfg.Rec.Emit(recorder.Event{Type: recorder.EventRunEnd, Text: res.FinalText})
			return res, nil
		}

		var results []llm.Block
		for _, tu := range toolUses {
			out := cfg.Registry.Dispatch(ctx, tu.Name, tu.Input)
			cfg.Rec.Emit(recorder.Event{
				Type:   recorder.EventToolResult,
				Name:   tu.Name,
				Input:  tu.Input,
				Result: out.Content,
				IsErr:  out.IsError,
			})
			results = append(results, llm.Block{
				Type:      llm.BlockToolResult,
				ToolUseID: tu.ID,
				Content:   out.Content,
				IsError:   out.IsError,
			})
		}
		messages = append(messages, llm.Message{Role: llm.RoleUser, Content: results})
	}

	cfg.Rec.Emit(recorder.Event{Type: recorder.EventError, Text: "reached MaxTurns without completion"})
	return res, fmt.Errorf("reached MaxTurns (%d) without completion", cfg.MaxTurns)
}

// MarshalInput is a tiny helper for callers/tests that need to build tool
// inputs.
func MarshalInput(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}
