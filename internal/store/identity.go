package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"teamkb/internal/domain"
)

// BootstrapInfo contains the stable ids created for a fresh installation.
type BootstrapInfo struct {
	AllEmployeesGroupID     string
	AdminGroupID            string
	NativeConnectionID      string
	NativeSpaceID           string
	DefaultAdminInitialized bool
}

// Bootstrap ensures the baseline groups, the built-in native source and its
// space exist, and creates the documented default admin (admin/admin) once
// when no password is set. It is safe to call on every server start and never
// resets an existing password.
func (s *Store) Bootstrap(ctx context.Context) (BootstrapInfo, error) {
	var out BootstrapInfo
	var err error
	out.AllEmployeesGroupID, err = s.ensureGroup(ctx, "all-employees", "Every authenticated employee in the organisation")
	if err != nil {
		return out, err
	}
	out.AdminGroupID, err = s.ensureGroup(ctx, "kb-admins", "Knowledge base platform administrators (superusers)")
	if err != nil {
		return out, err
	}

	if err := s.Pool.QueryRow(ctx, `
		insert into source_connections (kind, display_name, config)
		values ('native', 'kb-native', '{}'::jsonb)
		on conflict (kind, display_name) do update set display_name=excluded.display_name
		returning id::text`).Scan(&out.NativeConnectionID); err != nil {
		return out, fmt.Errorf("ensure native connection: %w", err)
	}
	if err := s.Pool.QueryRow(ctx, `
		insert into spaces (name, source_connection_id, default_acl_group_id)
		values ('KB Native', $1::uuid, $2::uuid)
		on conflict (name) do update set source_connection_id=excluded.source_connection_id
		returning id::text`, out.NativeConnectionID, out.AllEmployeesGroupID).Scan(&out.NativeSpaceID); err != nil {
		return out, fmt.Errorf("ensure native space: %w", err)
	}
	out.DefaultAdminInitialized, err = s.ensureDefaultAdmin(ctx)
	if err != nil {
		return out, err
	}
	return out, nil
}

func (s *Store) ensureGroup(ctx context.Context, name, description string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		insert into kb_groups (name, description)
		values ($1, $2)
		on conflict (name) do update set description=coalesce(kb_groups.description, excluded.description)
		returning id::text`, name, description).Scan(&id)
	return id, err
}

// EnsureGroup is the exported form used by source connectors that need to
// materialise a source team as a KBGroup before importing documents.
func (s *Store) EnsureGroup(ctx context.Context, name, description string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", errors.New("group name is required")
	}
	return s.ensureGroup(ctx, name, description)
}

func (s *Store) GroupIDByName(ctx context.Context, name string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `select id::text from kb_groups where name=$1`, name).Scan(&id)
	return id, err
}

func (s *Store) UpsertUser(ctx context.Context, id, email, displayName string) error {
	if id == "" || email == "" {
		return errors.New("user id and email are required")
	}
	_, err := s.Pool.Exec(ctx, `
		insert into users (id, email, display_name, updated_at)
		values ($1, $2, $3, now())
		on conflict (id) do update set email=excluded.email, display_name=excluded.display_name,
			active=true, updated_at=now()`, id, email, displayName)
	return err
}

func (s *Store) AddUserToKBGroup(ctx context.Context, userID, groupName string) error {
	_, err := s.Pool.Exec(ctx, `
		insert into kb_group_members (kb_group_id, member_type, member_id, source)
		select g.id, 'user', $1, 'manual' from kb_groups g where g.name=$2
		on conflict do nothing`, userID, groupName)
	return err
}

// DefaultOwner implements the confirmed rule: the creator's team is the
// owner. Non-org team KBGroups are considered; all-employees and kb-admins are
// role groups, not teams. If the user belongs to no team group, the creator is
// the fallback user owner (the caller can always make an admin transfer).
func (s *Store) DefaultOwner(ctx context.Context, p domain.Principal) (domain.SubjectKind, string, error) {
	var groupID string
	err := s.Pool.QueryRow(ctx, `
		select g.id::text
		from kb_group_members m join kb_groups g on g.id=m.kb_group_id
		where m.member_type='user' and m.member_id=$1
		  and g.name not in ('all-employees', 'kb-admins')
		order by g.name
		limit 1`, string(p.ID)).Scan(&groupID)
	if err == nil {
		return domain.SubjectGroup, groupID, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SubjectUser, string(p.ID), nil
	}
	return "", "", err
}

func (s *Store) GroupExists(ctx context.Context, id string) (bool, error) {
	var exists bool
	err := s.Pool.QueryRow(ctx, `select exists(select 1 from kb_groups where id=$1::uuid)`, id).Scan(&exists)
	return exists, err
}

// ResolvePrincipal expands a user's current KBGroup memberships. The caller
// supplies the authenticated user id; it must never be taken from a request
// body. Group membership changes are visible on the next request.
func (s *Store) ResolvePrincipal(ctx context.Context, userID domain.UserID) (domain.Principal, error) {
	var p domain.Principal
	var active, mustChange bool
	row := s.Pool.QueryRow(ctx, `select email, active, must_change_password from users where id=$1`, string(userID))
	if err := row.Scan(&p.Email, &active, &mustChange); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return p, fmt.Errorf("principal not found: %w", err)
		}
		return p, err
	}
	if !active {
		return p, errors.New("principal is inactive")
	}
	p.ID = userID
	p.MustChangePassword = mustChange
	rows, err := s.Pool.Query(ctx, `
		select distinct m.kb_group_id::text
		from kb_group_members m
		where m.member_type='user' and m.member_id=$1`, string(userID))
	if err != nil {
		return p, err
	}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			rows.Close()
			return p, err
		}
		p.GroupIDs = append(p.GroupIDs, domain.GroupID(g))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return p, err
	}
	rows.Close()
	if err := s.Pool.QueryRow(ctx, `
		select exists(
		  select 1 from kb_group_members m
		  join kb_groups g on g.id=m.kb_group_id
		  where g.name='kb-admins' and m.member_type='user' and m.member_id=$1
		)`, string(userID)).Scan(&p.IsAdmin); err != nil {
		return p, err
	}
	return p, nil
}
