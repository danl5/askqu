package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"teamkb/internal/domain"
)

const (
	DefaultAdminUserID   = "admin"
	DefaultAdminPassword = "admin"
	defaultAdminEmail    = "admin@askqu.local"
	MinPasswordRunes     = 8
	maxPasswordBytes     = 72 // bcrypt input limit
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrWeakPassword       = errors.New("new password must contain at least 8 characters")
	ErrPasswordTooLong    = errors.New("new password must be at most 72 bytes")
	ErrPasswordUnchanged  = errors.New("new password must be different from the current password")
)

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// ensureDefaultAdmin creates the first-run administrator with the documented
// admin/admin starter password. If an older admin row exists without a
// password, it receives the same starter password once. Existing passwords
// are never reset.
func (s *Store) ensureDefaultAdmin(ctx context.Context) (bool, error) {
	var existingHash *string
	err := s.Pool.QueryRow(ctx, `select password_hash from users where id=$1`, DefaultAdminUserID).Scan(&existingHash)
	needsPassword := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !needsPassword {
		return false, err
	}
	if err == nil && existingHash != nil {
		return false, nil
	}

	hash, err := hashPassword(DefaultAdminPassword)
	if err != nil {
		return false, err
	}
	created := false
	if needsPassword {
		tag, err := s.Pool.Exec(ctx, `
			insert into users (id, email, display_name, password_hash, must_change_password)
			values ($1, $2, '管理员', $3, true)
			on conflict (id) do nothing`, DefaultAdminUserID, defaultAdminEmail, hash)
		if err != nil {
			return false, err
		}
		created = tag.RowsAffected() > 0
	} else {
		tag, err := s.Pool.Exec(ctx, `
			update users set password_hash=$2, must_change_password=true, updated_at=now()
			where id=$1 and password_hash is null`, DefaultAdminUserID, hash)
		if err != nil {
			return false, err
		}
		created = tag.RowsAffected() > 0
	}
	if !created {
		return false, nil
	}
	if _, err := s.Pool.Exec(ctx, `
		insert into kb_group_members (kb_group_id, member_type, member_id, source)
		select g.id, 'user', $1, 'manual' from kb_groups g
		where g.name in ('all-employees', 'kb-admins')
		on conflict do nothing`, DefaultAdminUserID); err != nil {
		return false, err
	}
	return true, nil
}

// AuthenticatePassword resolves a username (user id) + password to a current
// principal. Group membership is read fresh. A nil hash or inactive user
// deliberately returns the same generic error as a wrong password.
func (s *Store) AuthenticatePassword(ctx context.Context, username, password string) (domain.Principal, error) {
	var p domain.Principal
	username = strings.TrimSpace(username)
	var hash *string
	var active bool
	err := s.Pool.QueryRow(ctx, `select password_hash, active from users where id=$1`, username).Scan(&hash, &active)
	if err != nil || hash == nil || !active {
		return p, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(*hash), []byte(password)) != nil {
		return p, ErrInvalidCredentials
	}
	p, err = s.ResolvePrincipal(ctx, domain.UserID(username))
	if err != nil {
		return domain.Principal{}, ErrInvalidCredentials
	}
	return p, nil
}

// ChangePassword verifies the current password, validates the replacement and
// clears the forced-change flag. The caller's current session token remains
// valid; other credentials are not revoked by this method.
func (s *Store) ChangePassword(ctx context.Context, userID, currentPassword, newPassword string) error {
	if len([]rune(newPassword)) < MinPasswordRunes {
		return ErrWeakPassword
	}
	if len([]byte(newPassword)) > maxPasswordBytes {
		return ErrPasswordTooLong
	}
	if newPassword == currentPassword {
		return ErrPasswordUnchanged
	}
	var hash *string
	var active bool
	err := s.Pool.QueryRow(ctx, `select password_hash, active from users where id=$1`, userID).Scan(&hash, &active)
	if err != nil || hash == nil || !active {
		return ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(*hash), []byte(currentPassword)) != nil {
		return ErrInvalidCredentials
	}
	newHash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `
		update users
		set password_hash=$2, must_change_password=false, password_changed_at=now(), updated_at=now()
		where id=$1`, userID, newHash)
	return err
}
