package summarizer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientOpenAICompatibleExternalEndpoint(t *testing.T) {
	var gotPath, gotAuth string
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": " External summary. "}}},
			"usage":   map[string]int{"prompt_tokens": 12, "completion_tokens": 3},
		})
	}))
	defer srv.Close()

	cfg := Config{BaseURL: srv.URL + "/v1", APIKey: "external-secret", Model: "external-chat-model",
		Timeout: 5 * time.Second, MaxOutputTokens: 64, DisableThinking: false}
	client := NewClient(cfg)
	gotSummary, usage, err := client.Complete(context.Background(), "system rule", "document text", 0)
	if err != nil {
		t.Fatal(err)
	}
	if gotSummary != "External summary." || usage.PromptTokens != 12 || usage.CompletionTokens != 3 {
		t.Fatalf("summary=%q usage=%+v", gotSummary, usage)
	}
	if gotPath != "/v1/chat/completions" || gotAuth != "Bearer external-secret" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if got["model"] != "external-chat-model" || got["max_tokens"] != float64(64) {
		t.Fatalf("body=%v", got)
	}
	if _, present := got["chat_template_kwargs"]; present {
		t.Fatalf("generic external provider must not receive Qwen-only chat_template_kwargs: %v", got)
	}
	messages, _ := got["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("messages=%v", got["messages"])
	}
	first, _ := messages[0].(map[string]any)
	if first["role"] != "system" || !strings.Contains(first["content"].(string), "system rule") {
		t.Fatalf("system message not forwarded: %v", messages)
	}
}

func TestClientThinkingOffForQwen(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": "ok"}}}})
	}))
	defer srv.Close()
	client := NewClient(Config{BaseURL: srv.URL + "/v1", Model: "Qwen3.5-4B-Q4_K_M", Timeout: 5 * time.Second, DisableThinking: true})
	if _, _, err := client.Complete(context.Background(), "s", "u", 16); err != nil {
		t.Fatal(err)
	}
	kw, _ := got["chat_template_kwargs"].(map[string]any)
	if kw == nil || kw["enable_thinking"] != false {
		t.Fatalf("Qwen local mode must disable thinking: %v", got["chat_template_kwargs"])
	}
}
