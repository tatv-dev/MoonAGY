package server

import (
	"encoding/json"
	"moonagy/internal/adapters/protocol"
	"moonagy/internal/domain/config"
	"moonagy/internal/domain/router"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestTextToolsGateway(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req protocol.OpenAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Stream || len(req.Tools) > 0 || req.ToolChoice != nil {
			t.Error("not a text request")
			return
		}
		prompt, _ := req.Messages[0].Content.(string)
		match := regexp.MustCompile(`"call":"([^"]+)"`).FindStringSubmatch(prompt)
		if len(match) != 2 {
			t.Error("missing marker")
			return
		}
		text := `{"call":"` + match[1] + `","name":"read_file","arguments":{"path":"demo.go"}}`
		json.NewEncoder(w).Encode(protocol.OpenAIResponse{Choices: []protocol.OpenAIChoice{{FinishReason: "stop", Message: &protocol.OpenAIRespMsg{Content: text}}}})
	}))
	defer upstream.Close()
	s := Server{httpClient: upstream.Client()}
	target := router.ResolvedTarget{Provider: config.ProviderConfig{BaseURL: upstream.URL}, Model: config.ModelConfig{ID: "demo", SupportsTools: true, EmulatedTools: []string{"read_file"}}}
	var req protocol.GeminiRequest
	if err := json.Unmarshal([]byte(`{"contents":[{"role":"user","parts":[{"text":"read demo.go"}]}],"tools":[{"functionDeclarations":[{"name":"read_file","parameters":{"type":"OBJECT","properties":{"path":{"type":"STRING"}},"required":["path"]}}]}]}`), &req); err != nil {
		t.Fatal(err)
	}
	for _, stream := range []bool{false, true} {
		w := httptest.NewRecorder()
		_, _, _, err := s.executeOpenAITarget(t.Context(), w, config.Config{}, &req, target, stream, stream)
		body := w.Body.String()
		if err != nil || !strings.Contains(body, "functionCall") || !strings.Contains(body, "demo.go") || stream && !strings.Contains(body, "data:") {
			t.Fatalf("%v: %s", err, body)
		}
	}
}
