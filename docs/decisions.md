# Decisions

Lightweight ADR log. Newest first. Each entry: context, decision, status.

## ADR-0004: Support both Anthropic and OpenAI-completions wire formats

- **Context:** Production target is Claude (Anthropic Messages API, native tool
  use). The requested cheap *testing* models (GLM, Kimi, DeepSeek) are on
  Fireworks, which speaks the OpenAI chat-completions format. Both are reachable
  via the exe.dev metadata gateway.
- **Decision:** Define a provider-neutral message/tool model and write two thin
  adapters. The agent loop stays provider-agnostic.
- **Status:** Accepted. Adapters to be implemented.

## ADR-0003: Reach the gateway via the metadata endpoint

- **Context:** The named integration `llm.int.exe.xyz` is **not attached** to
  this VM (returns "integration not found"). The low-level metadata gateway
  `http://169.254.169.254/gateway/llm/<provider>` works with no API keys.
- **Decision:** Use the metadata gateway endpoint. Make the base URL
  configurable so we can switch to a named integration later without code
  changes.
- **Status:** Accepted. See [findings.md](findings.md).

## ADR-0002: Hermetic Go via Bazel, stdlib-only, static binaries

- **Context:** "Use Bazel for everything except git/gh; don't rely on host
  tools. Prefer Go, stdlib-only, statically linked."
- **Decision:** bzlmod with `rules_go` 0.61.1 + `gazelle` 0.51.3, a downloaded
  Go SDK (1.25.4) rather than the host toolchain, and `.bazelrc` forcing
  `pure` + `static`. No third-party Go modules.
- **Status:** Accepted. Verified: `//cmd/agent:agent` builds a statically
  linked ELF.

## ADR-0001: Append-only, git-backed audit trail

- **Context:** Core requirement — auditable trail; edits commit; no resets.
- **Decision:** Each run gets a git worktree + branch. Every successful file
  edit is one commit. Undo only via `git revert`. Three correlated streams
  (source tree, agent traces, bazel invocations); every trace/invocation record
  carries the current source commit hash.
- **Status:** Accepted. Implementation pending.
