package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"teamkb/internal/domain"
	"teamkb/internal/store"
)

type passwordLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// handlePasswordLogin is the bootstrap-friendly login path. A successful login
// issues an ordinary personal token owned by the user; if the account still
// carries the starter password, every other API route stays blocked until
// handleChangePassword succeeds.
func (s *Server) handlePasswordLogin(w http.ResponseWriter, r *http.Request) {
	var req passwordLoginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Username) == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "bad_credentials", "用户名和密码都不能为空")
		return
	}
	p, err := s.Store.AuthenticatePassword(r.Context(), req.Username, req.Password)
	if err != nil {
		if errors.Is(err, store.ErrInvalidCredentials) {
			writeError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码不正确")
			return
		}
		s.serverError(w, "password login", err)
		return
	}
	raw, _, err := s.Store.CreateAPIToken(r.Context(), string(p.ID), "web-login", 30)
	if err != nil {
		s.serverError(w, "issue login token", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":                raw,
		"user_id":              string(p.ID),
		"email":                p.Email,
		"is_admin":             p.IsAdmin,
		"must_change_password": p.MustChangePassword,
	})
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, p domain.Principal) {
	var req changePasswordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	err := s.Store.ChangePassword(r.Context(), string(p.ID), req.CurrentPassword, req.NewPassword)
	switch {
	case errors.Is(err, store.ErrInvalidCredentials):
		writeError(w, http.StatusBadRequest, "invalid_current_password", "当前密码不正确")
	case errors.Is(err, store.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
	case errors.Is(err, store.ErrPasswordTooLong):
		writeError(w, http.StatusBadRequest, "password_too_long", err.Error())
	case errors.Is(err, store.ErrPasswordUnchanged):
		writeError(w, http.StatusBadRequest, "password_unchanged", err.Error())
	case err != nil:
		s.serverError(w, "change password", err)
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "must_change_password": false})
	}
}
