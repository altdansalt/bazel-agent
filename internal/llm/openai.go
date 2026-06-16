package llm

import (
	"context"
	"encoding/json"
	"fmt"
)

// OpenAICompletions adapts the OpenAI chat-completions API, used by the
// Fireworks (and OpenAI) providers on the gateway. Base is the gateway base
// URL; Path is the provider-specific suffix.
type OpenAICompletions struct {
	Base         string
	Path         string
	ProviderName string
}

func (o *OpenAICompletions) Name() string { return o.ProviderName }

// Wire types for chat-completions.
type oaiToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // "function"
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // JSON-encoded string
	} `json:"function"`
}

type oaiMessage struct {
	Role       string        `json:"role"` // system, user, assistant, tool
	Content    string        `json:"content,omitempty"`
	ToolCalls  []oaiToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

type oaiTool struct {
	Type     string `json:"type"` // "function"
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type oaiRequest struct {
	Model       string       `json:"model"`
	MaxTokens   int          `json:"max_tokens,omitempty"`
	Messages    []oaiMessage `json:"messages"`
	Tools       []oaiTool    `json:"tools,omitempty"`
	Temperature *float64     `json:"temperature,omitempty"`
}

type oaiResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string     `json:"finish_reason"`
		Message      oaiMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (o *OpenAICompletions) Complete(ctx context.Context, req Request) (*Response, error) {
	wire := oaiRequest{
		Model:       req.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
	}
	if req.System != "" {
		wire.Messages = append(wire.Messages, oaiMessage{Role: "system", Content: req.System})
	}

	for _, m := range req.Messages {
		// A neutral message may mix text/tool_use (assistant) or carry
		// tool_result blocks (sent in the user turn). chat-completions wants
		// one assistant message with tool_calls, and one "tool" message per
		// result, so we may emit several wire messages per neutral message.
		var text string
		var toolCalls []oaiToolCall
		for _, b := range m.Content {
			switch b.Type {
			case BlockText, BlockThinking:
				text += b.Text
			case BlockToolUse:
				tc := oaiToolCall{ID: b.ID, Type: "function"}
				tc.Function.Name = b.Name
				args := string(b.Input)
				if args == "" {
					args = "{}"
				}
				tc.Function.Arguments = args
				toolCalls = append(toolCalls, tc)
			case BlockToolResult:
				wire.Messages = append(wire.Messages, oaiMessage{
					Role: "tool", ToolCallID: b.ToolUseID, Content: b.Content,
				})
			}
		}
		if text != "" || len(toolCalls) > 0 {
			wire.Messages = append(wire.Messages, oaiMessage{
				Role: string(m.Role), Content: text, ToolCalls: toolCalls,
			})
		}
	}

	for _, t := range req.Tools {
		var wt oaiTool
		wt.Type = "function"
		wt.Function.Name = t.Name
		wt.Function.Description = t.Description
		wt.Function.Parameters = t.InputSchema
		wire.Tools = append(wire.Tools, wt)
	}

	url := o.Base + o.Path
	raw, err := postJSON(ctx, url, nil, wire)
	if err != nil {
		return nil, err
	}

	var or oaiResponse
	if err := json.Unmarshal(raw, &or); err != nil {
		return nil, fmt.Errorf("decode chat-completions response: %w (body: %s)", err, truncate(raw, 1000))
	}
	if len(or.Choices) == 0 {
		return nil, fmt.Errorf("chat-completions: no choices (body: %s)", truncate(raw, 1000))
	}
	choice := or.Choices[0]

	out := &Response{
		StopReason: normalizeFinishReason(choice.FinishReason),
		Model:      or.Model,
		Raw:        raw,
		Usage: Usage{
			InputTokens:  or.Usage.PromptTokens,
			OutputTokens: or.Usage.CompletionTokens,
		},
	}
	if choice.Message.Content != "" {
		out.Content = append(out.Content, Block{Type: BlockText, Text: choice.Message.Content})
	}
	for _, tc := range choice.Message.ToolCalls {
		args := tc.Function.Arguments
		if args == "" {
			args = "{}"
		}
		out.Content = append(out.Content, Block{
			Type: BlockToolUse, ID: tc.ID, Name: tc.Function.Name,
			Input: json.RawMessage(args),
		})
	}
	return out, nil
}

// normalizeFinishReason maps chat-completions finish reasons onto the
// Anthropic-style stop reasons the agent loop uses.
func normalizeFinishReason(r string) string {
	switch r {
	case "tool_calls":
		return "tool_use"
	case "stop":
		return "end_turn"
	case "length":
		return "max_tokens"
	default:
		return r
	}
}
