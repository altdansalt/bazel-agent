// Package llm provides a provider-neutral interface to chat/tool-use LLMs,
// with adapters for the Anthropic Messages API and the OpenAI
// chat-completions API. Both are reached through the exe.dev LLM gateway.
//
// The agent loop speaks only these neutral types; adapters translate to and
// from each provider's wire format.
package llm

import (
	"context"
	"encoding/json"
)

// Role identifies who produced a message.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// BlockType discriminates the kinds of content within a message.
type BlockType string

const (
	// BlockText is plain assistant or user text.
	BlockText BlockType = "text"
	// BlockThinking is model reasoning, captured for the audit trail.
	BlockThinking BlockType = "thinking"
	// BlockToolUse is a model request to invoke a tool.
	BlockToolUse BlockType = "tool_use"
	// BlockToolResult carries the result of a tool invocation back to the model.
	BlockToolResult BlockType = "tool_result"
)

// Block is one piece of message content. Which fields are meaningful depends
// on Type.
type Block struct {
	Type BlockType `json:"type"`

	// Text is set for BlockText and BlockThinking.
	Text string `json:"text,omitempty"`

	// Tool-use fields (BlockToolUse).
	ID    string          `json:"id,omitempty"`    // provider tool-call id
	Name  string          `json:"name,omitempty"`  // tool name
	Input json.RawMessage `json:"input,omitempty"` // tool arguments (JSON object)

	// Tool-result fields (BlockToolResult).
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"` // result payload (text)
	IsError   bool   `json:"is_error,omitempty"`
}

// Message is a single turn in the conversation.
type Message struct {
	Role    Role    `json:"role"`
	Content []Block `json:"content"`
}

// ToolDef describes a tool the model may call. InputSchema is a JSON Schema
// object describing the tool's arguments.
type ToolDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Request is a provider-neutral completion request.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Tools       []ToolDef
	MaxTokens   int
	Temperature *float64 // nil = provider default
}

// Usage records token accounting for an exchange.
type Usage struct {
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
}

// Response is a provider-neutral completion response.
type Response struct {
	Content    []Block         // assistant content blocks
	StopReason string          // normalized: "end_turn", "tool_use", "max_tokens", ...
	Usage      Usage           //
	Model      string          // model id the provider reports having used
	Raw        json.RawMessage // verbatim provider response, for the audit trail
}

// ToolUses returns the tool-use blocks in the response, if any.
func (r *Response) ToolUses() []Block {
	var out []Block
	for _, b := range r.Content {
		if b.Type == BlockToolUse {
			out = append(out, b)
		}
	}
	return out
}

// Provider is a chat/tool-use LLM backend.
type Provider interface {
	// Complete runs one request/response exchange.
	Complete(ctx context.Context, req Request) (*Response, error)
	// Name identifies the provider (e.g. "anthropic", "fireworks").
	Name() string
}
