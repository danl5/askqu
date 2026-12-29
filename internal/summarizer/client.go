package summarizer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
}

type Client struct {
	cfg  Config
	http *http.Client
}

func NewClient(cfg Config) *Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: timeout}}
}

func (c *Client) endpoint() string {
	u := strings.TrimRight(c.cfg.BaseURL, "/")
	if strings.HasSuffix(u, "/chat/completions") {
		return u
	}
	return u + "/chat/completions"
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model              string         `json:"model"`
	Messages           []chatMessage  `json:"messages"`
	Temperature        float64        `json:"temperature"`
	MaxTokens          int            `json:"max_tokens"`
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Usage Usage `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// Complete sends one OpenAI-compatible chat completion request. The same
// client works against a local llama.cpp server or an internal LiteLLM-style
// gateway; only the base URL/model/key change.
func (c *Client) Complete(ctx context.Context, systemPrompt, userPrompt string, maxTokens int) (string, Usage, error) {
	if maxTokens <= 0 {
		maxTokens = c.cfg.MaxOutputTokens
	}
	body := chatRequest{
		Model:       c.cfg.Model,
		Messages:    []chatMessage{{Role: "system", Content: systemPrompt}, {Role: "user", Content: userPrompt}},
		Temperature: 0.2,
		MaxTokens:   maxTokens,
	}
	if c.cfg.DisableThinking {
		// Qwen3.5 defaults to thinking; summary generation only needs a short
		// non-thinking answer. Chat templates that do not know this kwarg
		// simply ignore it; if a gateway rejects it, set KB_SUMMARY_THINKING_OFF=0.
		body.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return "", Usage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(), bytes.NewReader(raw))
	if err != nil {
		return "", Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", Usage{}, fmt.Errorf("summary LLM: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", Usage{}, fmt.Errorf("summary LLM response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(data))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		return "", Usage{}, fmt.Errorf("summary LLM HTTP %d: %s", resp.StatusCode, snippet)
	}
	var out chatResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return "", Usage{}, fmt.Errorf("summary LLM returned invalid JSON: %w", err)
	}
	if out.Error != nil && out.Error.Message != "" {
		return "", out.Usage, fmt.Errorf("summary LLM error: %s", out.Error.Message)
	}
	if len(out.Choices) == 0 {
		return "", out.Usage, fmt.Errorf("summary LLM returned no choices")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), out.Usage, nil
}
