# Findings

Environment, gateway, and experiment notes. Append-only-ish; correct entries
in place when something changes, but keep dated notes.

## 2026-06-16 — Environment

- Working dir `/home/exedev/bazel-agent`, fresh git repo (branch `main`).
- Host tools present: `bazel`/`bazelisk` (v1.29.0, Bazel 9.1.1), `go` 1.26.4,
  `git`, `gh`. Per project rules we build through Bazel, not host `go`.
- Platform: Linux 6.12.90, x86-64. Running in a tmux on an exe.dev VM.

## 2026-06-16 — LLM gateway

- Named integration `llm.int.exe.xyz` is **not attached** to this VM:
  requests return `integration not found or not attached to this VM`.
- The low-level metadata gateway works with **no API keys**:
  `http://169.254.169.254/gateway/llm/<provider>` where `<provider>` is
  `anthropic`, `openai`, or `fireworks`.
- Verified working:
  - Anthropic: `POST .../anthropic/v1/messages` with `anthropic-version:
    2023-06-01`. Clean response, native tool-use shape.
  - Fireworks: `POST .../fireworks/inference/v1/chat/completions`
    (OpenAI chat-completions format).
- Model list: `https://exe.dev/llm-gateway-models.json`.
- Bazel module lookup: `https://buildreg.exe.xyz/` (browsable BCR mirror;
  `/index.json` for the full dataset, `/llms.txt` for the agent API).

### Testing models — availability

Requested vs. actually on the gateway (Fireworks `accounts/fireworks/models/`):

| requested        | gateway id            | available |
|------------------|-----------------------|-----------|
| GLM-5.1          | `glm-5p1`             | ✅        |
| Kimi K2.7 Code   | `kimi-k2p7-code`      | ✅        |
| DeepSeek V4 Pro  | `deepseek-v4-pro`     | ✅        |
| Devstral 2       | —                     | ❌ absent |

Other potentially useful test models present: `deepseek-v4-flash`,
`kimi-k2p5`, `kimi-k2p6`, `minimax-m2p5/m2p7/m3`, `qwen3p6-plus`,
`qwen3p7-plus`, `gpt-oss-20b/120b`. Cheap Anthropic option: `claude-haiku-4-5`.

> **Note:** Devstral 2 is not available on the gateway. Need guidance on a
> substitute (DeepSeek V4 Flash and Qwen3.6 Plus are candidates).

### Observation: GLM-5.1 reasoning leakage

GLM-5.1 emitted visible step-by-step reasoning in the `content` field for a
trivial "reply with exactly X" prompt (and hit the token cap mid-reasoning).
Worth keeping in mind for the OpenAI-format adapter: some Fireworks models put
reasoning inline rather than in a separate field.
