package summarizer

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config describes the optional OpenAI-compatible chat endpoint used for
// summary generation. Empty BaseURL/Model means the feature is disabled.
type Config struct {
	BaseURL         string
	APIKey          string
	Model           string
	Concurrency     int
	Timeout         time.Duration
	MaxInputTokens  int
	MaxOutputTokens int
	MaxAttempts     int
	PromptVersion   string
	DisableThinking bool
}

func (c Config) Enabled() bool {
	return strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.Model) != ""
}

func envInt(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("invalid %s %q (want a positive integer)", name, raw)
	}
	return v, nil
}

// FromEnv reads the optional summary model configuration. With no base URL
// and model set, the summary feature is simply disabled (Enabled() == false).
func FromEnv() (Config, error) {
	c := Config{
		BaseURL:         strings.TrimRight(strings.TrimSpace(os.Getenv("KB_SUMMARY_LLM_BASE_URL")), "/"),
		APIKey:          os.Getenv("KB_SUMMARY_LLM_API_KEY"),
		Model:           strings.TrimSpace(os.Getenv("KB_SUMMARY_LLM_MODEL")),
		Concurrency:     2,
		Timeout:         90 * time.Second,
		MaxInputTokens:  4096,
		MaxOutputTokens: 256,
		MaxAttempts:     3,
		PromptVersion:   "summary.v1",
		DisableThinking: os.Getenv("KB_SUMMARY_THINKING_OFF") != "0",
	}
	if raw := strings.TrimSpace(os.Getenv("KB_SUMMARY_CONCURRENCY")); raw != "" {
		v, err := envInt("KB_SUMMARY_CONCURRENCY", c.Concurrency)
		if err != nil {
			return c, err
		}
		c.Concurrency = v
	}
	if raw := strings.TrimSpace(os.Getenv("KB_SUMMARY_TIMEOUT")); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return c, fmt.Errorf("invalid KB_SUMMARY_TIMEOUT %q", raw)
		}
		c.Timeout = d
	}
	if raw := strings.TrimSpace(os.Getenv("KB_SUMMARY_MAX_INPUT_TOKENS")); raw != "" {
		v, err := envInt("KB_SUMMARY_MAX_INPUT_TOKENS", c.MaxInputTokens)
		if err != nil {
			return c, err
		}
		c.MaxInputTokens = v
	}
	if raw := strings.TrimSpace(os.Getenv("KB_SUMMARY_MAX_OUTPUT_TOKENS")); raw != "" {
		v, err := envInt("KB_SUMMARY_MAX_OUTPUT_TOKENS", c.MaxOutputTokens)
		if err != nil {
			return c, err
		}
		c.MaxOutputTokens = v
	}
	if raw := strings.TrimSpace(os.Getenv("KB_SUMMARY_MAX_ATTEMPTS")); raw != "" {
		v, err := envInt("KB_SUMMARY_MAX_ATTEMPTS", c.MaxAttempts)
		if err != nil {
			return c, err
		}
		c.MaxAttempts = v
	}
	if raw := strings.TrimSpace(os.Getenv("KB_SUMMARY_PROMPT_VERSION")); raw != "" {
		c.PromptVersion = raw
	}
	return c, nil
}
