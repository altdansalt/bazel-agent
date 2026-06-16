package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

// Anthropic adapts the Anthropic Messages API (native tool use). Base is the
// gateway base URL; the provider path is appended.
type Anthropic struct {
	Base string
}

func (a *Anthropic) Name() string { return "anthropic" }

// Wire types for the Messages API.
type antBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`

	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`
}

type antMessage struct {
	Role    string     `json:"role"`
	Content []antBlock `json:"content"`
}

type antTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type antRequest struct {
	Model       string       `json:"model"`
	MaxTokens   int          `json:"max_tokens"`
	System      string       `json:"system,omitempty"`
	Messages    []antMessage `json:"messages"`
	Tools       []antTool    `json:"tools,omitempty"`
	Temperature *float64     `json:"temperature,omitempty"`
}

type antResponse struct {
	ID         string     `json:"id"`
	Model      string     `json:"model"`
	Content    []antBlock `json:"content"`
	StopReason string     `json:"stop_reason"`
	Usage      struct {
		InputTokens              int `json:"input_tokens"`
		OutputTokens             int `json:"output_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

func (a *Anthropic) Complete(ctx context.Context, req Request) (*Response, error) {
	wire := antRequest{
		Model:       req.Model,
		MaxTokens:   req.MaxTokens,
		System:      req.System,
		Temperature: req.Temperature,
	}
	for _, m := range req.Messages {
		wm := antMessage{Role: string(m.Role)}
		for _, b := range m.Content {
			switch b.Type {
			case BlockText, BlockThinking:
				// Thinking is sent back as text; we don't re-submit signed
				// thinking blocks (extended thinking is not enabled).
				wm.Content = append(wm.Content, antBlock{Type: "text", Text: b.Text})
			case BlockToolUse:
				wm.Content = append(wm.Content, antBlock{
					Type: "tool_use", ID: b.ID, Name: b.Name, Input: b.Input,
				})
			case BlockToolResult:
				wm.Content = append(wm.Content, antBlock{
					Type: "tool_result", ToolUseID: b.ToolUseID,
					Content: b.Content, IsError: b.IsError,
				})
			}
		}
		wire.Messages = append(wire.Messages, wm)
	}
	for _, t := range req.Tools {
		wire.Tools = append(wire.Tools, antTool{
			Name: t.Name, Description: t.Description, InputSchema: t.InputSchema,
		})
	}

	url := a.Base + "/anthropic/v1/messages"
	raw, err := postJSON(ctx, url, map[string]string{
		"anthropic-version": "2023-06-01",
	}, wire)
	if err != nil {
		return nil, err
	}

	var ar antResponse
	if err := json.Unmarshal(raw, &ar); err != nil {
		return nil, fmt.Errorf("decode anthropic response: %w (body: %s)", err, truncate(raw, 1000))
	}

	out := &Response{
		StopReason: ar.StopReason,
		Model:      ar.Model,
		Raw:        raw,
		Usage: Usage{
			InputTokens:      ar.Usage.InputTokens,
			OutputTokens:     ar.Usage.OutputTokens,
			CacheReadTokens:  ar.Usage.CacheReadInputTokens,
			CacheWriteTokens: ar.Usage.CacheCreationInputTokens,
		},
	}
	for _, b := range ar.Content {
		switch b.Type {
		case "text":
			out.Content = append(out.Content, Block{Type: BlockText, Text: b.Text})
		case "thinking":
			out.Content = append(out.Content, Block{Type: BlockThinking, Text: b.Text})
		case "tool_use":
			out.Content = append(out.Content, Block{
				Type: BlockToolUse, ID: b.ID, Name: b.Name, Input: b.Input,
			})
		}
	}
	return out, nil
}
