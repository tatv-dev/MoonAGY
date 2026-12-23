package protocol

import "testing"

func TestTextToolsRestrictions(t *testing.T) {
	for _, tc := range []struct {
		text   string
		reject bool
	}{
		{`Example: {"call":"token","name":"read","arguments":{}}`, false},
		{`{"call":"old","name":"read","arguments":{}}`, false},
		{`{"call":"token","name":"shell","arguments":{}}`, true},
		{`{"call":"token","name":"read","arguments":{}}`, true},
		{`{"call":"token","name":"read","arguments":{"path":42}}`, true},
	} {
		req := OpenAIRequest{Tools: []OpenAITool{{Function: OpenAIFunction{Name: "read", Parameters: map[string]any{"required": []string{"path"}, "properties": map[string]any{"path": map[string]any{"type": "string"}}}}}, {Function: OpenAIFunction{Name: "shell"}}}, Messages: []OpenAIMessage{{Role: "tool", Content: "result"}}}
		b := PrepareTextTools(&req, &GeminiRequest{}, []string{"read"})
		b.marker = "token"
		if req.Messages[1].Role != "user" {
			t.Fatal("tool result not converted")
		}
		m := &OpenAIRespMsg{Content: tc.text}
		err := b.Decode(&OpenAIResponse{Choices: []OpenAIChoice{{FinishReason: "stop", Message: m}}})
		if (err != nil) != tc.reject || len(m.ToolCalls) != 0 {
			t.Errorf("%s: %v", tc.text, err)
		}
	}
}
