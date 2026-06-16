// Package tools implements the fixed, small tool set the harness exposes to the
// model: read_file, grep, write_file, edit_file, and bazel. The harness — not
// the model — mediates every call: file tools are confined to the run
// worktree, edits commit to git, and bazel is invoked with harness-controlled
// flags.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/dstowell/bazel-agent/internal/llm"
	"github.com/dstowell/bazel-agent/internal/recorder"
	"github.com/dstowell/bazel-agent/internal/workspace"
)

// Env is the shared context handed to every tool handler.
type Env struct {
	WS    *workspace.Workspace
	Rec   *recorder.Recorder
	Bazel BazelConfig
}

// Result is the outcome of a tool call, returned to the model as a tool_result.
type Result struct {
	Content string
	IsError bool
}

func errResult(format string, args ...any) Result {
	return Result{Content: fmt.Sprintf(format, args...), IsError: true}
}

// Handler executes a tool call.
type Handler func(ctx context.Context, env *Env, input json.RawMessage) Result

// Tool couples a tool definition with its handler.
type Tool struct {
	Def     llm.ToolDef
	Handler Handler
}

// Registry is the dispatchable set of tools for a run.
type Registry struct {
	env   *Env
	tools map[string]Tool
	order []string
}

// NewRegistry builds the standard tool set bound to env.
func NewRegistry(env *Env) *Registry {
	r := &Registry{env: env, tools: map[string]Tool{}}
	for _, t := range standardTools() {
		r.tools[t.Def.Name] = t
		r.order = append(r.order, t.Def.Name)
	}
	return r
}

// Defs returns the tool definitions to advertise to the model, in a stable
// order.
func (r *Registry) Defs() []llm.ToolDef {
	defs := make([]llm.ToolDef, 0, len(r.order))
	for _, name := range r.order {
		defs = append(defs, r.tools[name].Def)
	}
	return defs
}

// Dispatch runs the named tool with the given input.
func (r *Registry) Dispatch(ctx context.Context, name string, input json.RawMessage) Result {
	t, ok := r.tools[name]
	if !ok {
		return errResult("unknown tool %q", name)
	}
	return t.Handler(ctx, r.env, input)
}

func standardTools() []Tool {
	return []Tool{
		readFileTool(),
		grepTool(),
		writeFileTool(),
		editFileTool(),
		bazelTool(),
	}
}

// resolveInWorkspace cleans a model-supplied relative path and verifies it
// stays inside the run worktree. Absolute paths and paths escaping the
// worktree are rejected.
func resolveInWorkspace(wsDir, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("path is required")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("path must be relative to the workspace, got absolute %q", rel)
	}
	abs := filepath.Clean(filepath.Join(wsDir, rel))
	within, err := filepath.Rel(wsDir, abs)
	if err != nil {
		return "", err
	}
	if within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes the workspace", rel)
	}
	return abs, nil
}
