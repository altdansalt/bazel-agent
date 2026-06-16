package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dstowell/bazel-agent/internal/llm"
	"github.com/dstowell/bazel-agent/internal/recorder"
)

// maxReadBytes caps how much of a file is returned to the model in one read.
const maxReadBytes = 200 * 1024

// ---- read_file ----

func readFileTool() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "read_file",
			Description: "Read a UTF-8 text file from the workspace. Returns the file contents with 1-based line numbers. Use offset/limit to page through large files.",
			InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Path relative to the workspace root."},
    "offset": {"type": "integer", "description": "1-based first line to return (default 1)."},
    "limit": {"type": "integer", "description": "Maximum number of lines to return."}
  },
  "required": ["path"]
}`),
		},
		Handler: handleReadFile,
	}
}

func handleReadFile(ctx context.Context, env *Env, input json.RawMessage) Result {
	var args struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return errResult("invalid arguments: %v", err)
	}
	abs, err := resolveInWorkspace(env.WS.Dir, args.Path)
	if err != nil {
		return errResult("%v", err)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return errResult("read %s: %v", args.Path, err)
	}
	if len(data) > maxReadBytes {
		data = data[:maxReadBytes]
	}
	lines := strings.Split(string(data), "\n")
	start := args.Offset
	if start < 1 {
		start = 1
	}
	end := len(lines)
	if args.Limit > 0 && start-1+args.Limit < end {
		end = start - 1 + args.Limit
	}
	var b strings.Builder
	for i := start - 1; i < end && i < len(lines); i++ {
		fmt.Fprintf(&b, "%6d\t%s\n", i+1, lines[i])
	}
	if b.Len() == 0 {
		return Result{Content: "(empty or no lines in range)"}
	}
	return Result{Content: b.String()}
}

// ---- write_file ----

func writeFileTool() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "write_file",
			Description: "Create a new file or completely overwrite an existing one, then commit the change to git. Prefer edit_file for targeted changes to existing files.",
			InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Path relative to the workspace root."},
    "content": {"type": "string", "description": "Full file contents to write."}
  },
  "required": ["path", "content"]
}`),
		},
		Handler: handleWriteFile,
	}
}

func handleWriteFile(ctx context.Context, env *Env, input json.RawMessage) Result {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return errResult("invalid arguments: %v", err)
	}
	abs, err := resolveInWorkspace(env.WS.Dir, args.Path)
	if err != nil {
		return errResult("%v", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return errResult("mkdir: %v", err)
	}
	if err := os.WriteFile(abs, []byte(args.Content), 0o644); err != nil {
		return errResult("write %s: %v", args.Path, err)
	}
	return commitEdit(ctx, env, fmt.Sprintf("write %s", args.Path))
}

// ---- edit_file ----

func editFileTool() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "edit_file",
			Description: "Replace an exact string in an existing file, then commit the change to git. old_string must occur exactly once unless replace_all is true.",
			InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "path": {"type": "string", "description": "Path relative to the workspace root."},
    "old_string": {"type": "string", "description": "Exact text to replace."},
    "new_string": {"type": "string", "description": "Replacement text."},
    "replace_all": {"type": "boolean", "description": "Replace every occurrence instead of requiring a unique match."}
  },
  "required": ["path", "old_string", "new_string"]
}`),
		},
		Handler: handleEditFile,
	}
}

func handleEditFile(ctx context.Context, env *Env, input json.RawMessage) Result {
	var args struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return errResult("invalid arguments: %v", err)
	}
	if args.OldString == args.NewString {
		return errResult("old_string and new_string are identical")
	}
	abs, err := resolveInWorkspace(env.WS.Dir, args.Path)
	if err != nil {
		return errResult("%v", err)
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return errResult("read %s: %v", args.Path, err)
	}
	content := string(data)
	n := strings.Count(content, args.OldString)
	if n == 0 {
		return errResult("old_string not found in %s", args.Path)
	}
	if n > 1 && !args.ReplaceAll {
		return errResult("old_string occurs %d times in %s; pass replace_all or provide a more specific string", n, args.Path)
	}
	replacements := 1
	updated := strings.Replace(content, args.OldString, args.NewString, 1)
	if args.ReplaceAll {
		replacements = n
		updated = strings.ReplaceAll(content, args.OldString, args.NewString)
	}
	if err := os.WriteFile(abs, []byte(updated), 0o644); err != nil {
		return errResult("write %s: %v", args.Path, err)
	}
	return commitEdit(ctx, env, fmt.Sprintf("edit %s (%d replacement(s))", args.Path, replacements))
}

// commitEdit commits the current worktree state and records a commit event.
// The tool_result returned to the model reports the resulting commit.
func commitEdit(ctx context.Context, env *Env, message string) Result {
	hash, err := env.WS.CommitAll(ctx, message)
	if err != nil {
		return errResult("commit failed: %v", err)
	}
	if hash == "" {
		return Result{Content: "no changes to commit (file content unchanged)"}
	}
	env.Rec.Emit(recorder.Event{Type: recorder.EventCommit, Commit: hash, Text: message})
	return Result{Content: fmt.Sprintf("committed %s: %s", hash[:min(12, len(hash))], message)}
}

// ---- grep ----

func grepTool() Tool {
	return Tool{
		Def: llm.ToolDef{
			Name:        "grep",
			Description: "Search the workspace for a regular expression (Go/RE2 syntax). Returns matching lines as path:line:text. Skips the .git directory and binary files.",
			InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "pattern": {"type": "string", "description": "RE2 regular expression."},
    "path": {"type": "string", "description": "Subdirectory to search, relative to the workspace root (default: whole workspace)."},
    "glob": {"type": "string", "description": "Optional filename glob filter, e.g. *.go."},
    "max_results": {"type": "integer", "description": "Maximum matching lines to return (default 200)."}
  },
  "required": ["pattern"]
}`),
		},
		Handler: handleGrep,
	}
}

func handleGrep(ctx context.Context, env *Env, input json.RawMessage) Result {
	var args struct {
		Pattern    string `json:"pattern"`
		Path       string `json:"path"`
		Glob       string `json:"glob"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal(input, &args); err != nil {
		return errResult("invalid arguments: %v", err)
	}
	re, err := regexp.Compile(args.Pattern)
	if err != nil {
		return errResult("invalid pattern: %v", err)
	}
	root := env.WS.Dir
	if args.Path != "" {
		root, err = resolveInWorkspace(env.WS.Dir, args.Path)
		if err != nil {
			return errResult("%v", err)
		}
	}
	limit := args.MaxResults
	if limit <= 0 {
		limit = 200
	}

	var out strings.Builder
	count := 0
	truncated := false
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // skip unreadable entries
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if args.Glob != "" {
			if ok, _ := filepath.Match(args.Glob, d.Name()); !ok {
				return nil
			}
		}
		data, err := os.ReadFile(p)
		if err != nil || isBinary(data) {
			return nil
		}
		rel, _ := filepath.Rel(env.WS.Dir, p)
		for i, line := range strings.Split(string(data), "\n") {
			if re.MatchString(line) {
				if count >= limit {
					truncated = true
					return fs.SkipAll
				}
				fmt.Fprintf(&out, "%s:%d:%s\n", rel, i+1, line)
				count++
			}
		}
		return nil
	})
	if walkErr != nil {
		return errResult("search failed: %v", walkErr)
	}
	if count == 0 {
		return Result{Content: "no matches"}
	}
	if truncated {
		fmt.Fprintf(&out, "... (truncated at %d matches)\n", limit)
	}
	return Result{Content: out.String()}
}

// isBinary reports whether data looks like a binary file (contains a NUL in
// the first 8KB).
func isBinary(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	for i := 0; i < n; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}
