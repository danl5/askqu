package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
)

type APITokenInfo struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CreateAPIToken returns the raw token exactly once. expiresInDays <= 0 uses a
// default of 90 days; maximum 365 days. Only the hash is persisted.
func (s *Store) CreateAPIToken(ctx context.Context, userID, name string, expiresInDays int) (string, APITokenInfo, error) {
	var info APITokenInfo
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 100 {
		return "", info, errors.New("token name is required and at most 100 characters")
	}
	if expiresInDays <= 0 {
		expiresInDays = 90
	}
	if expiresInDays > 365 {
		expiresInDays = 365
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", info, err
	}
	secret := "kb_" + base64.RawURLEncoding.EncodeToString(raw[:])
	prefix := secret[:10]
	expires := time.Now().Add(time.Duration(expiresInDays) * 24 * time.Hour)
	hash := hashToken(secret)
	err := s.Pool.QueryRow(ctx, `
		insert into api_tokens (user_id, name, token_hash, token_prefix, expires_at)
		values ($1, $2, $3, $4, $5)
		returning id::text, user_id, name, token_prefix, created_at, expires_at`,
		userID, name, hash, prefix, expires).Scan(
		&info.ID, &info.UserID, &info.Name, &info.Prefix, &info.CreatedAt, &info.ExpiresAt)
	if err != nil {
		return "", info, fmt.Errorf("create API token: %w", err)
	}
	return secret, info, nil
}

func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]APITokenInfo, error) {
	rows, err := s.Pool.Query(ctx, `
		select id::text, user_id, name, token_prefix, created_at, expires_at, last_used_at
		from api_tokens
		where user_id=$1 and revoked_at is null
		order by created_at desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]APITokenInfo, 0)
	for rows.Next() {
		var t APITokenInfo
		if err := rows.Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAPIToken only revokes tokens owned by userID.
func (s *Store) RevokeAPIToken(ctx context.Context, userID, tokenID string) error {
	tag, err := s.Pool.Exec(ctx, `
		update api_tokens set revoked_at=now()
		where id=$1::uuid and user_id=$2 and revoked_at is null`, tokenID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// ResolveAPIToken validates an opaque user token and returns the current
// principal (group membership is always read fresh). It never accepts an
// ambiguous expired/revoked token.
func (s *Store) ResolveAPIToken(ctx context.Context, raw string) (domain.Principal, error) {
	var p domain.Principal
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 200 {
		return p, errors.New("invalid token")
	}
	hash := hashToken(raw)
	var userID string
	var expiresAt *time.Time
	var revokedAt *time.Time
	var tokenID string
	err := s.Pool.QueryRow(ctx, `
		select user_id, expires_at, revoked_at, id::text
		from api_tokens where token_hash=$1`, hash).Scan(&userID, &expiresAt, &revokedAt, &tokenID)
	if err != nil {
		return p, errors.New("invalid token")
	}
	if revokedAt != nil {
		return p, errors.New("token revoked")
	}
	if expiresAt != nil && !expiresAt.After(time.Now()) {
		return p, errors.New("token expired")
	}
	p, err = s.ResolvePrincipal(ctx, domain.UserID(userID))
	if err != nil {
		return p, err
	}
	// Throttle last_used updates to avoid one UPDATE per request.
	_, _ = s.Pool.Exec(ctx, `
		update api_tokens set last_used_at=now()
		where id=$1::uuid and (last_used_at is null or last_used_at < now() - interval '5 minutes')`, tokenID)
	return p, nil
}
