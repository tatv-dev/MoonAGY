package protocol

import (
	"encoding/json"
	"unicode/utf8"
)

// AnthropicRequest represents an Anthropic Messages API request (/v1/messages).
type AnthropicRequest struct {
	Model         string                 `json:"model"`
	MaxTokens     int                    `json:"max_tokens"`
	Stream        bool                   `json:"stream,omitempty"`
	System        []AnthropicTextBlock   `json:"system,omitempty"`
	Messages      []AnthropicMessage     `json:"messages"`
	Tools         []AnthropicTool        `json:"tools,omitempty"`
	ToolChoice    *AnthropicToolChoice   `json:"tool_choice,omitempty"`
	Temperature   *float64               `json:"temperature,omitempty"`
	TopP          *float64               `json:"top_p,omitempty"`
	TopK          *int                   `json:"top_k,omitempty"`
	StopSequences []string               `json:"stop_sequences,omitempty"`
	Thinking      *AnthropicThinking     `json:"thinking,omitempty"`
	OutputConfig  *AnthropicOutputConfig `json:"output_config,omitempty"`
}

type AnthropicCacheControl struct {
	Type string `json:"type"` // "ephemeral"
}

type AnthropicTextBlock struct {
	Type         string                 `json:"type"`
	Text         string                 `json:"text"`
	CacheControl *AnthropicCacheControl `json:"cache_control,omitempty"`
}

type AnthropicMessage struct {
	Role    string                  `json:"role"` // "user" or "assistant"
	Content []AnthropicContentBlock `json:"content"`
}

type AnthropicContentBlock struct {
	Type         string                 `json:"type"` // text, thinking, image, video, tool_use, tool_result
	Text         string                 `json:"text,omitempty"`
	Thinking     string                 `json:"thinking,omitempty"`
	Signature    string                 `json:"signature,omitempty"`
	Source       *AnthropicMediaSource  `json:"source,omitempty"`
	ID           string                 `json:"id,omitempty"`
	Name         string                 `json:"name,omitempty"`
	Input        any                    `json:"input,omitempty"`
	ToolUseID    string                 `json:"tool_use_id,omitempty"`
	Content      any                    `json:"content,omitempty"`
	IsError      bool                   `json:"is_error,omitempty"`
	CacheControl *AnthropicCacheControl `json:"cache_control,omitempty"`
}

type AnthropicMediaSource struct {
	Type      string `json:"type"` // "base64" or "url"
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type AnthropicTool struct {
	Name         string                 `json:"name"`
	Description  string                 `json:"description,omitempty"`
	InputSchema  map[string]any         `json:"input_schema"`
	CacheControl *AnthropicCacheControl `json:"cache_control,omitempty"`
}

type AnthropicToolChoice struct {
	Type string `json:"type"` // "auto", "any", "tool"
	Name string `json:"name,omitempty"`
}

type AnthropicThinking struct {
	Type         string `json:"type"` // "adaptive", "enabled", "disabled"
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

type AnthropicOutputConfig struct {
	Effort string `json:"effort,omitempty"` // minimal, low, medium, high, xhigh, max
}

// AnthropicResponse represents a non-streaming Anthropic Messages response.
type AnthropicResponse struct {
	ID         string                  `json:"id"`
	Type       string                  `json:"type"`
	Role       string                  `json:"role"`
	Model      string                  `json:"model"`
	Content    []AnthropicContentBlock `json:"content"`
	StopReason string                  `json:"stop_reason"`
	Usage      AnthropicUsage          `json:"usage"`
}

type AnthropicUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

// AnthropicStreamEvent parses SSE event payloads from Anthropic /v1/messages.
type AnthropicStreamEvent struct {
	Type         string                 `json:"type"`
	Index        int                    `json:"index,omitempty"`
	Message      *AnthropicResponse     `json:"message,omitempty"`
	ContentBlock *AnthropicContentBlock `json:"content_block,omitempty"`
	Delta        *AnthropicDelta        `json:"delta,omitempty"`
	Usage        *AnthropicUsage        `json:"usage,omitempty"`
	Error        *AnthropicAPIError     `json:"error,omitempty"`
}

type AnthropicDelta struct {
	Type        string `json:"type,omitempty"` // text_delta, thinking_delta, signature_delta, input_json_delta
	Text        string `json:"text,omitempty"`
	Thinking    string `json:"thinking,omitempty"`
	Signature   string `json:"signature,omitempty"`
	PartialJSON string `json:"partial_json,omitempty"`
	StopReason  string `json:"stop_reason,omitempty"`
}

type AnthropicAPIError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// UsageSnapshot captures normalized token accounting for telemetry & Gemini usageMetadata.
type UsageSnapshot struct {
	InputTokens        int
	OutputTokens       int
	CacheCreationToken int
	CacheReadTokens    int
	ThoughtTokens      int
	StopReason         string
	ResponseID         string
}

// InspectRequestSignals extracts lightweight routing signals (media presence,
// approximate character length, background-request markers) without storing body.
type RequestSignals struct {
	HasImage          bool
	HasVideo          bool
	HasTools          bool
	MessageCount      int
	ApproxInputTokens int
	SystemPreview     string
	LastUserPreview   string
}

func ExtractRequestSignals(req *GeminiRequest) RequestSignals {
	var sig RequestSignals
	if req == nil {
		return sig
	}
	sig.MessageCount = len(req.Contents)
	for _, t := range req.Tools {
		if len(t.FunctionDeclarations) > 0 {
			sig.HasTools = true
		}
	}

	totalChars := 0
	if sys := req.EffectiveSystem(); sys != nil {
		for _, p := range sys.Parts {
			totalChars += len(p.Text)
			if sig.SystemPreview == "" && p.Text != "" {
				sig.SystemPreview = truncate(p.Text, 300)
			}
		}
	}

	for _, c := range req.Contents {
		for _, p := range c.Parts {
			totalChars += len(p.Text)
			if p.InlineData != nil {
				if isMimePrefix(p.InlineData.MimeType, "image/") {
					sig.HasImage = true
				} else if isMimePrefix(p.InlineData.MimeType, "video/") {
					sig.HasVideo = true
				}
			}
			if p.FileData != nil {
				if isMimePrefix(p.FileData.MimeType, "image/") {
					sig.HasImage = true
				} else if isMimePrefix(p.FileData.MimeType, "video/") {
					sig.HasVideo = true
				}
			}
			if p.FunctionCall != nil {
				if b, err := json.Marshal(p.FunctionCall); err == nil {
					totalChars += len(b)
				}
			}
			if p.FunctionResponse != nil {
				if b, err := json.Marshal(p.FunctionResponse); err == nil {
					totalChars += len(b)
				}
			}
			if (c.Role == "" || c.Role == "user") && p.Text != "" {
				sig.LastUserPreview = truncate(p.Text, 300)
			}
		}
	}

	if totalChars > 0 {
		sig.ApproxInputTokens = max(1, totalChars/4)
	}
	return sig
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	cut := s[:maxLen]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}

func isMimePrefix(mime, prefix string) bool {
	if len(mime) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		a := mime[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if a != prefix[i] {
			return false
		}
	}
	return true
}
