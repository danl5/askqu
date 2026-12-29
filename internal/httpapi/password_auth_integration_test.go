package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"teamkb/internal/store"
)

func TestDefaultAdminPasswordAndForcedChange(t *testing.T) {
	dsn := os.Getenv("KB_TEST_DATABASE_URL")
	if dsn == "" || os.Getenv("KB_TEST_RESET_SCHEMA") != "1" {
		t.Skip("set KB_TEST_DATABASE_URL and KB_TEST_RESET_SCHEMA=1 for the Postgres integration test")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.Pool.Exec(ctx, `drop schema if exists public cascade; create schema public;`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, "0005_summary_generation.sql"); err != nil {
		t.Fatal(err)
	}
	boot, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !boot.DefaultAdminInitialized {
		t.Fatal("fresh bootstrap must initialize the default admin")
	}
	admin, err := st.AuthenticatePassword(ctx, "admin", "admin")
	if err != nil {
		t.Fatalf("default admin login: %v", err)
	}
	if !admin.IsAdmin || !admin.MustChangePassword {
		t.Fatalf("default admin principal: %+v", admin)
	}
	if _, err := st.AuthenticatePassword(ctx, "admin", "not-admin"); !errors.Is(err, store.ErrInvalidCredentials) {
		t.Fatalf("wrong password error = %v", err)
	}

	api := NewServer(st, boot, false, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(api.Handler())
	defer ts.Close()
	do := func(method, path, body, token string) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		raw, _ := io.ReadAll(resp.Body)
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out
	}

	status, body := do("POST", "/api/auth/login", `{"username":"admin","password":"admin"}`, "")
	if status != http.StatusOK {
		t.Fatalf("login = %d %v", status, body)
	}
	token, _ := body["token"].(string)
	if token == "" || body["must_change_password"] != true {
		t.Fatalf("login response missing token/flag: %v", body)
	}

	status, body = do("GET", "/api/docs", "", token)
	if status != http.StatusForbidden || errCode(body) != "password_change_required" {
		t.Fatalf("protected API before change = %d %v", status, body)
	}
	status, body = do("GET", "/api/me", "", token)
	if status != http.StatusOK || body["must_change_password"] != true {
		t.Fatalf("me before change = %d %v", status, body)
	}

	status, body = do("POST", "/api/auth/change-password", `{"current_password":"wrong","new_password":"new-password-2026"}`, token)
	if status != http.StatusBadRequest || errCode(body) != "invalid_current_password" {
		t.Fatalf("bad current password = %d %v", status, body)
	}
	status, body = do("POST", "/api/auth/change-password", `{"current_password":"admin","new_password":"short"}`, token)
	if status != http.StatusBadRequest || errCode(body) != "weak_password" {
		t.Fatalf("weak password = %d %v", status, body)
	}
	status, body = do("POST", "/api/auth/change-password", `{"current_password":"admin","new_password":"new-password-2026"}`, token)
	if status != http.StatusOK || body["must_change_password"] != false {
		t.Fatalf("change password = %d %v", status, body)
	}
	status, body = do("GET", "/api/me", "", token)
	if status != http.StatusOK || body["must_change_password"] != false {
		t.Fatalf("me after change = %d %v", status, body)
	}
	status, _ = do("GET", "/api/docs", "", token)
	if status != http.StatusOK {
		t.Fatalf("protected API after change = %d", status)
	}

	status, _ = do("POST", "/api/auth/login", `{"username":"admin","password":"admin"}`, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("old default password after change = %d, want 401", status)
	}
	status, body = do("POST", "/api/auth/login", `{"username":"admin","password":"new-password-2026"}`, "")
	if status != http.StatusOK || body["must_change_password"] != false {
		t.Fatalf("new password login = %d %v", status, body)
	}

	// Bootstrap must never reset a changed password.
	boot2, err := st.Bootstrap(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if boot2.DefaultAdminInitialized {
		t.Fatal("bootstrap reinitialized the already-configured admin")
	}
	if _, err := st.AuthenticatePassword(ctx, "admin", "new-password-2026"); err != nil {
		t.Fatalf("password after second bootstrap: %v", err)
	}
	if _, err := st.AuthenticatePassword(ctx, "admin", "admin"); !errors.Is(err, store.ErrInvalidCredentials) {
		t.Fatalf("default password came back after bootstrap: %v", err)
	}
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}
