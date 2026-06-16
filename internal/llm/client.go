package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// DefaultGatewayBase is the exe.dev low-level metadata LLM gateway. It requires
// no API keys; the gateway authenticates the VM. Override with the
// BAZEL_AGENT_GATEWAY environment variable (e.g. to point at a named
// integration hostname).
const DefaultGatewayBase = "http://169.254.169.254/gateway/llm"

// GatewayBase returns the configured gateway base URL.
func GatewayBase() string {
	if v := os.Getenv("BAZEL_AGENT_GATEWAY"); v != "" {
		return v
	}
	return DefaultGatewayBase
}

// httpClient is shared across providers. Generous timeout: agent turns with
// large contexts and reasoning can take a while.
var httpClient = &http.Client{Timeout: 10 * time.Minute}

// postJSON sends body as JSON to url with the given headers and returns the
// response body. Non-2xx responses become errors that include the body.
func postJSON(ctx context.Context, url string, headers map[string]string, body any) ([]byte, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post %s: %w", url, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s: http %d: %s", url, resp.StatusCode, truncate(respBody, 2000))
	}
	return respBody, nil
}

func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "…"
}

// New returns a provider by name. Known names: "anthropic", "fireworks".
func New(provider string) (Provider, error) {
	switch provider {
	case "anthropic":
		return &Anthropic{Base: GatewayBase()}, nil
	case "fireworks":
		return &OpenAICompletions{Base: GatewayBase(), Path: "/fireworks/inference/v1/chat/completions", ProviderName: "fireworks"}, nil
	case "openai":
		return &OpenAICompletions{Base: GatewayBase(), Path: "/openai/v1/chat/completions", ProviderName: "openai"}, nil
	default:
		return nil, fmt.Errorf("unknown provider %q (want anthropic, fireworks, or openai)", provider)
	}
}
