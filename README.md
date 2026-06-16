# bazel-agent

An auditable, headless coding-agent harness for Bazel repositories.

The harness offers a deliberately small set of tools to an LLM — **bazel**,
**read file**, **edit file**, **search (grep)** — and keeps a complete,
append-only record of everything the agent does. The harness (not the model)
controls how Bazel is actually invoked.

## Why

The goal is to run an agent headless on a problem and end up with a full,
auditable trail of its work in addition to the final output. Three correlated
streams are recorded, all tied back to source-tree commits:

- **Source tree** — tracked in a dedicated git worktree/branch. Every file
  edit is a commit. No resets, only reverts: an append-only history.
- **Agent traces** — prompts, thinking, tool calls, and responses.
- **Bazel invocations** — exact argv, environment, exit code, and output.

## Project conventions

- Bazel for everything except `git` and `gh`. No reliance on host tools.
- Go, stdlib-only, statically linked binaries.
- LLM access via the exe.dev LLM gateway.
- Document goals, decisions, findings, experiments, and status in this repo.

See [`docs/`](docs/) for goals, architecture, decisions, findings, and the
running status log.

## Building

```sh
bazel build //cmd/agent:agent
```
