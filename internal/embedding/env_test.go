package embedding

import "testing"

func TestFromEnvSelectsOpenAICompatibleEmbedding(t *testing.T) {
	t.Setenv("KB_EMBEDDING_MODE", "openai")
	t.Setenv("KB_EMBEDDING_URL", "https://embeddings.example.com/v1")
	t.Setenv("KB_EMBEDDING_MODEL", "text-embedding-3-small")
	t.Setenv("KB_EMBEDDING_API_KEY", "embedding-secret")
	t.Setenv("KB_EMBEDDING_DIM", "1024")
	t.Setenv("KB_EMBEDDING_SEND_DIMENSIONS", "0")

	emb, err := FromEnv()
	if err != nil {
		t.Fatal(err)
	}
	o, ok := emb.(*OpenAIEmbedder)
	if !ok {
		t.Fatalf("FromEnv returned %T, want *OpenAIEmbedder", emb)
	}
	if o.ModelName != "text-embedding-3-small" || o.Dimensions != 1024 ||
		o.APIKey != "embedding-secret" || o.SendDimensions {
		t.Fatalf("unexpected external embedding config: %+v", o)
	}
}
