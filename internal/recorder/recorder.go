// Package recorder writes the run's audit streams. There are three correlated
// streams for a run: the source tree (git, owned by package workspace), the
// agent trace, and the bazel invocation log. Every record this package writes
// carries the source-tree commit hash current at the time, so the trace and
// bazel logs can always be tied back to a tree state.
package recorder

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// EventType classifies a trace event.
type EventType string

const (
	EventRunStart    EventType = "run_start"
	EventPrompt      EventType = "prompt"       // input sent to the model
	EventAssistant   EventType = "assistant"    // assistant text
	EventThinking    EventType = "thinking"     // model reasoning
	EventToolUse     EventType = "tool_use"     // model requested a tool
	EventToolResult  EventType = "tool_result"  // result returned to the model
	EventUsage       EventType = "usage"        // token accounting for a turn
	EventCommit      EventType = "commit"       // a new source-tree commit
	EventError       EventType = "error"        //
	EventRunEnd      EventType = "run_end"      //
)

// Event is one record in trace.jsonl.
type Event struct {
	Seq    int             `json:"seq"`
	TS     string          `json:"ts"`
	Type   EventType       `json:"type"`
	Commit string          `json:"commit,omitempty"` // worktree HEAD at the time
	Text   string          `json:"text,omitempty"`
	Name   string          `json:"name,omitempty"`   // tool name
	Input  json.RawMessage `json:"input,omitempty"`  // tool args
	Result string          `json:"result,omitempty"` // tool result payload
	IsErr  bool            `json:"is_error,omitempty"`
	Usage  *UsageRecord    `json:"usage,omitempty"`
	Extra  json.RawMessage `json:"extra,omitempty"`
}

// UsageRecord is token accounting attached to a usage event.
type UsageRecord struct {
	Model            string `json:"model"`
	InputTokens      int    `json:"input_tokens"`
	OutputTokens     int    `json:"output_tokens"`
	CacheReadTokens  int    `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int    `json:"cache_write_tokens,omitempty"`
}

// BazelInvocation is one record in bazel.jsonl.
type BazelInvocation struct {
	Seq        int      `json:"seq"`
	TS         string   `json:"ts"`
	Commit     string   `json:"commit,omitempty"`
	Argv       []string `json:"argv"`        // full argv the harness ran
	ExitCode   int      `json:"exit_code"`   //
	DurationMS int64    `json:"duration_ms"` //
	StdoutRef  string   `json:"stdout_ref"`  // path to captured stdout
	StderrRef  string   `json:"stderr_ref"`  // path to captured stderr
}

// Recorder owns the on-disk audit files for one run.
type Recorder struct {
	dir string

	mu        sync.Mutex
	seq       int
	bazelSeq  int
	trace     *os.File
	bazelLog  *os.File
	bazelDir  string // bazel-logs/
	headFunc  func() string
}

// Dir returns the run directory.
func (r *Recorder) Dir() string { return r.dir }

// New creates the run directory layout under dir and opens the trace and bazel
// logs for appending. headFunc, if non-nil, supplies the current source-tree
// commit hash stamped onto each record.
func New(dir string, headFunc func() string) (*Recorder, error) {
	bazelDir := filepath.Join(dir, "bazel-logs")
	if err := os.MkdirAll(bazelDir, 0o755); err != nil {
		return nil, err
	}
	trace, err := os.OpenFile(filepath.Join(dir, "trace.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	bazelLog, err := os.OpenFile(filepath.Join(dir, "bazel.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		trace.Close()
		return nil, err
	}
	if headFunc == nil {
		headFunc = func() string { return "" }
	}
	return &Recorder{dir: dir, trace: trace, bazelLog: bazelLog, bazelDir: bazelDir, headFunc: headFunc}, nil
}

// Close flushes and closes the audit files.
func (r *Recorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err1 := r.trace.Close()
	err2 := r.bazelLog.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

// Emit writes a trace event, stamping it with sequence, timestamp, and the
// current source-tree commit. It returns the event as written.
func (r *Recorder) Emit(e Event) (Event, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	e.Seq = r.seq
	e.TS = time.Now().UTC().Format(time.RFC3339Nano)
	if e.Commit == "" {
		e.Commit = r.headFunc()
	}
	if err := writeJSONL(r.trace, e); err != nil {
		return e, err
	}
	return e, nil
}

// CaptureBazelOutput returns paths for stdout/stderr capture files for the next
// bazel invocation and reserves a sequence number.
func (r *Recorder) CaptureBazelOutput() (seq int, stdoutPath, stderrPath string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bazelSeq++
	seq = r.bazelSeq
	stdoutPath = filepath.Join(r.bazelDir, fmt.Sprintf("%03d.out", seq))
	stderrPath = filepath.Join(r.bazelDir, fmt.Sprintf("%03d.err", seq))
	return seq, stdoutPath, stderrPath
}

// RecordBazel appends a bazel invocation record, stamping timestamp and the
// current source-tree commit. Seq should be the value returned by
// CaptureBazelOutput.
func (r *Recorder) RecordBazel(inv BazelInvocation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inv.TS = time.Now().UTC().Format(time.RFC3339Nano)
	if inv.Commit == "" {
		inv.Commit = r.headFunc()
	}
	return writeJSONL(r.bazelLog, inv)
}

func writeJSONL(f *os.File, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = f.Write(b)
	return err
}
