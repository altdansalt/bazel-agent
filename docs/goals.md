# Goals

## Overarching goal

Run an agent headless on a problem and end up with a **full, auditable trail**
of its work, in addition to the final output.

## Immediate goal

An agent harness that offers the LLM only these tools:

- **bazel** — but the *harness* invokes bazel and controls the flags.
- **read file**
- **edit file**
- **search files (grep)**

## Hard requirements

1. The harness creates a git **worktree** and **branch** for the run.
2. Every file edit results in a git **commit**.
3. **No git resets** — only reverts. The history is append-only and auditable.
4. Three streams are recorded and correlated:
   - the source tree (git commits),
   - agent traces (prompts, thinking, tool calls, responses),
   - bazel invocations (argv, flags, exit, output).
5. Every trace event and bazel invocation can be tied to a source-tree commit.

## Project constraints (for building the agent itself)

- Use Bazel for everything except `git` and `gh`. Do not rely on host tools.
- Prefer Go, stdlib-only, statically linked binaries.
- Use the exe.dev LLM gateway.
- Document everything: goals, decisions, findings, experiments, status.

## Testing models

Prefer cheaper-but-not-bargain-basement models for testing. Requested:
GLM-5.1, Kimi K2.7 Code, DeepSeek V4 Pro, Devstral 2. See
[findings.md](findings.md) for which are actually available on the gateway.
