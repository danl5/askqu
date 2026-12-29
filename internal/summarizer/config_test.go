package summarizer

import (
	"testing"
	"time"
)

func TestFromEnvSelectsExternalSummaryAPI(t *testing.T) {
	t.Setenv("KB_SUMMARY_LLM_BASE_URL", "https://chat.example.com/v1/")
	t.Setenv("KB_SUMMARY_LLM_MODEL", "external-chat-model")
	t.Setenv("KB_SUMMARY_LLM_API_KEY", "summary-secret")
	t.Setenv("KB_SUMMARY_THINKING_OFF", "0")
	t.Setenv("KB_SUMMARY_TIMEOUT", "45s")

	cfg, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled() || cfg.BaseURL != "https://chat.example.com/v1" ||
		cfg.Model != "external-chat-model" || cfg.APIKey != "summary-secret" ||
		cfg.Timeout != 45*time.Second || cfg.DisableThinking {
		t.Fatalf("unexpected external summary config: %+v", cfg)
	}
}
