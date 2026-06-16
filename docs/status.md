# Status log

Running journal, newest first.

## 2026-06-16 — Kickoff & scaffolding

**Done**

- Surveyed environment; confirmed toolchain (Bazel 9.1.1, Go 1.26.4, git, gh).
- Verified the exe.dev LLM gateway via the metadata endpoint for both Anthropic
  and Fireworks (see [findings.md](findings.md)).
- Scaffolded the Bazel/Go project: `MODULE.bazel` (rules_go 0.61.1, gazelle
  0.51.3, Go SDK 1.25.4), `.bazelrc` (pure + static), root `BUILD.bazel`
  (gazelle), and `//cmd/agent:agent`.
- Built and ran the placeholder binary — confirmed a statically linked ELF.
- Wrote docs: goals, architecture, decisions, findings, this status log.

**Next**

1. `internal/llm`: provider-neutral types + Anthropic and OpenAI-completions
   adapters against the metadata gateway. A one-shot CLI to exercise them.
2. `internal/recorder`: the three audit streams + run directory layout.
3. `internal/tools`: read/grep first (read-only), then edit (commit-per-edit),
   then bazel (flag-controlled invocation).
4. `internal/agent`: the tool-use loop tying it together.
5. Git worktree/branch setup for a run.

**Open questions for the user**

- Substitute for **Devstral 2** (not on the gateway)? Suggest DeepSeek V4 Flash
  or Qwen3.6 Plus.
- Default test model to wire up first?
