# Architecture

> Living document. Updated as the design solidifies. See
> [decisions.md](decisions.md) for the rationale behind individual choices and
> [status.md](status.md) for what is actually built.

## Overview

`bazel-agent` is a single statically-linked Go binary that drives an LLM
through an agent loop. The model is given a small, fixed tool set; the harness
mediates every tool call, controls how Bazel is invoked, and records three
correlated audit streams.

```
                 ┌─────────────────────────────────────────────┐
                 │                  harness                      │
   LLM gateway   │  ┌─────────┐   ┌──────────┐   ┌────────────┐  │
  ◀────────────▶ │  │  llm    │──▶│  agent   │──▶│   tools    │  │
  (anthropic /   │  │ adapter │   │  loop    │   │ bazel/read │  │
   fireworks)    │  └─────────┘   └────┬─────┘   │ /edit/grep │  │
                 │                     │         └─────┬──────┘  │
                 │              ┌──────▼──────┐        │         │
                 │              │   recorder  │◀───────┘         │
                 │              │ (3 streams) │                  │
                 │              └──────┬──────┘                  │
                 └─────────────────────┼────────────────────────┘
                                       │
                       ┌───────────────┼────────────────┐
                       ▼               ▼                 ▼
                  git worktree    trace.jsonl       bazel.jsonl
                  (source tree)  (agent events)   (invocations)
```

## Components

### 1. LLM adapter (`internal/llm`)

A provider-neutral message/tool model with adapters for two wire formats, both
reached through the exe.dev metadata gateway
(`http://169.254.169.254/gateway/llm/<provider>`):

- **Anthropic Messages API** (`/anthropic/v1/messages`) — native tool use;
  the production path (Claude models).
- **OpenAI chat-completions** (`/fireworks/inference/v1/chat/completions`) —
  for the cheaper Fireworks test models (GLM, Kimi, DeepSeek).

Neutral types: `Message`, content blocks (`text`, `thinking`, `tool_use`,
`tool_result`), `ToolDef`, and a `Usage` record. Adapters translate to/from
each wire format so the agent loop is provider-agnostic.

### 2. Agent loop (`internal/agent`)

Standard tool-use loop: send conversation + tool defs → receive assistant
message → if it contains tool calls, dispatch them via the tool layer, append
results, repeat → stop when the model emits no tool calls (or a budget/turn
limit is hit). Every step is handed to the recorder.

### 3. Tools (`internal/tools`)

The only tools exposed to the model:

| tool        | purpose                          | side effects                     |
|-------------|----------------------------------|----------------------------------|
| `bazel`     | run a bazel subcommand           | records an invocation            |
| `read_file` | read a file in the worktree      | none                             |
| `edit_file` | modify / create a file           | **git commit** per success       |
| `grep`      | search file contents             | none                             |

**Bazel flag control.** The model supplies a structured request (subcommand,
targets, a constrained set of args). The harness validates the subcommand
against an allowlist, strips/forbids dangerous flags, injects the flags it
wants to enforce, runs bazel, captures output, and records the full argv. The
model never gets to run an arbitrary shell.

**Edits → commits.** Each successful `edit_file` produces exactly one git
commit in the worktree branch. The commit message references the trace event
that caused it, so a reviewer can walk from any commit back to the prompt and
tool call that produced it. Undo is `git revert`, never reset.

### 4. Recorder (`internal/recorder`)

Owns the three audit streams for a run. Each agent event and bazel invocation
records the **current source-tree commit hash**, tying all three streams
together.

## Run layout (proposed)

Traces live outside the worktree so they are never committed into the code
under test:

```
runs/<run-id>/
  meta.json          run config: target repo, base commit, branch, model, ts
  trace.jsonl        agent events (prompt, thinking, tool_use, tool_result)
  bazel.jsonl        one record per bazel invocation
  bazel-logs/<n>     captured stdout/stderr per invocation
  worktree/          the git worktree for this run (branch run/<run-id>)
```

## Open questions

- Bazel subcommand allowlist and the exact forced-flag policy.
- Whether `bazel run` is ever allowed (it executes arbitrary code).
- Sandboxing of bazel relative to the worktree.
- Trace schema versioning.
