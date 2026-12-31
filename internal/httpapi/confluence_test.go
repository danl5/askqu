package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"teamkb/internal/confluencesource"
)

func TestConfluenceSourceAPI(t *testing.T) {
	e := newSourceAPITestEnv(t)
	ctx := context.Background()

	// Create with a paired basic-auth credential.
	code, body := e.do("POST", "/api/sources/confluence",
		`{"base_url":"https://wiki.example.com","space_key":"eng","description":"eng wiki",
		  "email":"alice@example.com","api_token":"tok123","default_tags":["wiki"]}`, "alice")
	if code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	var created struct {
		SourceID    string `json:"source_id"`
		DisplayName string `json:"display_name"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.SourceID == "" {
		t.Fatalf("bad create response: %s", body)
	}
	if created.DisplayName != "wiki.example.com/ENG" {
		t.Fatalf("display name = %q", created.DisplayName)
	}
	srcID := created.SourceID

	// The credential is stored encrypted as "email:token".
	kind, blob, err := e.st.GetSourceSecret(ctx, srcID)
	if err != nil {
		t.Fatal(err)
	}
	if kind != "confluence_basic" {
		t.Fatalf("secret kind = %q", kind)
	}
	plain, err := e.api.Secrets.Decrypt(blob)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "alice@example.com:tok123" {
		t.Fatalf("secret value = %q", plain)
	}

	// Config defaults.
	var ownerGroup string
	if err := e.st.Pool.QueryRow(ctx, `
		select config->>'owner_group' from source_connections where id=$1::uuid`, srcID).Scan(&ownerGroup); err != nil {
		t.Fatal(err)
	}
	if ownerGroup != "user:alice" {
		t.Fatalf("owner_group = %q", ownerGroup)
	}

	// Dedupe by (kind, host/space) — case-insensitive space key.
	code, body = e.do("POST", "/api/sources/confluence",
		`{"base_url":"https://wiki.example.com/","space_key":"ENG"}`, "bob")
	if code != 409 {
		t.Fatalf("dedupe must conflict: %d %s", code, body)
	}

	// Unpaired credential is a client error, not a 500.
	if code, body = e.do("POST", "/api/sources/confluence",
		`{"base_url":"https://wiki.example.com","space_key":"ops","email":"a@b.c"}`, "alice"); code != 400 {
		t.Fatalf("unpaired credential must be 400: %d %s", code, body)
	}
	// Bad base_url.
	if code, body = e.do("POST", "/api/sources/confluence",
		`{"base_url":"wiki.example.com","space_key":"ops"}`, "alice"); code != 400 {
		t.Fatalf("scheme-less base_url must be 400: %d %s", code, body)
	}

	// Strangers cannot edit; owner can; space identity is immutable.
	patch := `{"base_url":"https://wiki.example.com","space_key":"ENG","description":"v2","allowed_users":["alice","bob"]}`
	if code, body = e.do("PATCH", "/api/sources/"+srcID, patch, "bob"); code != 403 {
		t.Fatalf("stranger patch must be 403: %d %s", code, body)
	}
	if code, body = e.do("PATCH", "/api/sources/"+srcID, patch, "alice"); code != 200 {
		t.Fatalf("owner patch: %d %s", code, body)
	}
	if code, body = e.do("PATCH", "/api/sources/"+srcID,
		`{"base_url":"https://wiki.example.com","space_key":"OTHER"}`, "alice"); code != 400 {
		t.Fatalf("space identity change must be 400: %d %s", code, body)
	}

	// Sharing moves the source to bob's shared list.
	asBob := e.list("bob")
	if len(asBob.Shared) != 1 || asBob.Shared[0].ID != srcID {
		t.Fatalf("bob shared partition wrong: %+v", asBob)
	}

	// Sync dispatch goes through ConfluenceSyncOne with the source id.
	var syncedID string
	e.api.ConfluenceSyncOne = func(_ context.Context, id string) (confluencesource.SyncStats, error) {
		syncedID = id
		return confluencesource.SyncStats{SpaceKey: "ENG", Pages: 3, Created: 3}, nil
	}
	code, body = e.do("POST", "/api/sources/"+srcID+"/sync", "", "alice")
	if code != 200 {
		t.Fatalf("owner sync: %d %s", code, body)
	}
	if syncedID != srcID {
		t.Fatalf("sync called with %q, want %q", syncedID, srcID)
	}
	if !strings.Contains(string(body), "\"created\":3") {
		t.Fatalf("sync stats missing from response: %s", body)
	}
	if code, body = e.do("POST", "/api/sources/"+srcID+"/sync", "", "bob"); code != 403 {
		t.Fatalf("stranger sync must be 403: %d %s", code, body)
	}
}
