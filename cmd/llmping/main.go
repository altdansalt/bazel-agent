// Command llmping is a manual smoke test for the llm package and the exe.dev
// gateway. It is not part of the harness; it exists to exercise both wire
// formats (Anthropic and OpenAI chat-completions) by hand.
//
//	bazel run //cmd/llmping -- -provider fireworks -model accounts/fireworks/models/glm-5p1 "Say hi"
//	bazel run //cmd/llmping -- -provider anthropic -model claude-haiku-4-5 -tool "What is the weather in Paris?"
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/dstowell/bazel-agent/internal/llm"
)

func main() {
	provider := flag.String("provider", "anthropic", "provider: anthropic, fireworks, openai")
	model := flag.String("model", "claude-haiku-4-5", "model id")
	system := flag.String("system", "", "system prompt")
	maxTokens := flag.Int("max-tokens", 512, "max output tokens")
	withTool := flag.Bool("tool", false, "register a demo get_weather tool to test tool-use plumbing")
	flag.Parse()

	prompt := strings.Join(flag.Args(), " ")
	if prompt == "" {
		prompt = "Reply with exactly: GATEWAY_OK"
	}

	p, err := llm.New(*provider)
	if err != nil {
		fail(err)
	}

	req := llm.Request{
		Model:     *model,
		System:    *system,
		MaxTokens: *maxTokens,
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: []llm.Block{{Type: llm.BlockText, Text: prompt}}},
		},
	}
	if *withTool {
		req.Tools = []llm.ToolDef{{
			Name:        "get_weather",
			Description: "Get the current weather for a location.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"location":{"type":"string"}},"required":["location"]}`),
		}}
	}

	resp, err := p.Complete(context.Background(), req)
	if err != nil {
		fail(err)
	}

	fmt.Printf("model:       %s\n", resp.Model)
	fmt.Printf("stop_reason: %s\n", resp.StopReason)
	fmt.Printf("usage:       in=%d out=%d cache_r=%d cache_w=%d\n",
		resp.Usage.InputTokens, resp.Usage.OutputTokens,
		resp.Usage.CacheReadTokens, resp.Usage.CacheWriteTokens)
	for _, b := range resp.Content {
		switch b.Type {
		case llm.BlockText:
			fmt.Printf("\n[text]\n%s\n", b.Text)
		case llm.BlockThinking:
			fmt.Printf("\n[thinking]\n%s\n", b.Text)
		case llm.BlockToolUse:
			fmt.Printf("\n[tool_use] %s(%s) id=%s\n", b.Name, string(b.Input), b.ID)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "llmping:", err)
	os.Exit(1)
}
