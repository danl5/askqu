package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type GitHubSourceStatus struct {
	ID              string          `json:"id"`
	DisplayName     string          `json:"display_name"`
	Status          string          `json:"status"`
	Branch          string          `json:"branch"`
	Domain          string          `json:"domain"`
	OwnerGroup      string          `json:"owner_group"`
	DefaultGroup    string          `json:"default_group"`
	ReaderGroup     string          `json:"reader_group"`
	LastCommit      string          `json:"last_commit"`
	Documents       int             `json:"documents"`
	LastSyncedAt    *time.Time      `json:"last_synced_at,omitempty"`
	LastACLSyncedAt *time.Time      `json:"last_acl_synced_at,omitempty"`
	Config          json.RawMessage `json:"config,omitempty"`
}

func (s *Store) ListGitHubSourceStatuses(ctx context.Context) ([]GitHubSourceStatus, error) {
	rows, err := s.Pool.Query(ctx, `
		select sc.id::text, sc.display_name, sc.status,
		       coalesce(sc.config->>'branch',''), coalesce(sc.config->>'domain',''),
		       coalesce(sc.config->>'owner_group',''), coalesce(sc.config->>'default_group',''),
		       coalesce(sc.config->>'reader_group',''),
		       coalesce((select c.cursor->>'commit' from source_cursors c
		                 where c.source_connection_id=sc.id order by c.updated_at desc limit 1), ''),
		       (select count(*)::int from documents d
		         where d.source_connection_id=sc.id and d.status <> 'source_deleted'),
		       sc.last_synced_at, sc.last_acl_synced_at, sc.config::text
		from source_connections sc
		where sc.kind='github' and sc.deleted_at is null
		order by sc.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]GitHubSourceStatus, 0)
	for rows.Next() {
		var g GitHubSourceStatus
		var rawConfig string
		if err := rows.Scan(&g.ID, &g.DisplayName, &g.Status, &g.Branch, &g.Domain,
			&g.OwnerGroup, &g.DefaultGroup, &g.ReaderGroup, &g.LastCommit, &g.Documents,
			&g.LastSyncedAt, &g.LastACLSyncedAt, &rawConfig); err != nil {
			return nil, err
		}
		if rawConfig != "" {
			g.Config = json.RawMessage(rawConfig)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// UpsertGitHubSource stores a source configuration without touching secrets or
// sync history. displayName is owner/repo. The secret KB_GITHUB_TOKEN remains
// a server-side environment secret, not part of this JSON.
func (s *Store) UpsertGitHubSource(ctx context.Context, displayName string, config []byte) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		insert into source_connections (kind, display_name, config, status, updated_at)
		values ('github', $1, $2::jsonb, 'active', now())
		on conflict (kind, display_name) do update
		  set config=excluded.config, status='active', updated_at=now()
		returning id::text`, displayName, string(config)).Scan(&id)
	return id, err
}

// SeedGitHubSourceIfAbsent is used only for KB_GITHUB_REPOS_JSON at startup:
// UI edits in the DB must win over a repeated environment seed.
func (s *Store) SeedGitHubSourceIfAbsent(ctx context.Context, displayName string, config []byte) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `
		insert into source_connections (kind, display_name, config, status, updated_at)
		values ('github', $1, $2::jsonb, 'active', now())
		on conflict (kind, display_name) do nothing`, displayName, string(config))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

type AdminUserInfo struct {
	ID          string   `json:"id"`
	Email       string   `json:"email"`
	DisplayName string   `json:"display_name"`
	Active      bool     `json:"active"`
	IsAdmin     bool     `json:"is_admin"`
	Groups      []string `json:"groups"`
}

// ListAdminUsers is used only behind the requireAdmin handler. It returns
// group names (not ids) because names are what admins configure in KB admin.
func (s *Store) ListAdminUsers(ctx context.Context) ([]AdminUserInfo, error) {
	rows, err := s.Pool.Query(ctx, `
		select u.id, u.email, coalesce(u.display_name,''), u.active,
		       coalesce(array_agg(distinct g.name order by g.name) filter (where g.id is not null), '{}')
		from users u
		left join kb_group_members m on m.member_type='user' and m.member_id=u.id
		left join kb_groups g on g.id=m.kb_group_id
		group by u.id, u.email, u.display_name, u.active
		order by u.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AdminUserInfo, 0)
	for rows.Next() {
		var u AdminUserInfo
		if err := rows.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Active, &u.Groups); err != nil {
			return nil, err
		}
		for _, g := range u.Groups {
			if g == "kb-admins" {
				u.IsAdmin = true
			}
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

type AdminGroupInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Members     []string `json:"members"`
}

func (s *Store) ListAdminGroups(ctx context.Context) ([]AdminGroupInfo, error) {
	rows, err := s.Pool.Query(ctx, `
		select g.id::text, g.name, coalesce(g.description,''),
		       coalesce(array_agg(m.member_id order by m.member_id)
		                filter (where m.member_id is not null), '{}')
		from kb_groups g
		left join kb_group_members m on m.kb_group_id=g.id and m.member_type='user'
		group by g.id, g.name, g.description
		order by g.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]AdminGroupInfo, 0)
	for rows.Next() {
		var g AdminGroupInfo
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.Members); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) AddUserToKBGroupByID(ctx context.Context, groupID, userID string) error {
	_, err := s.Pool.Exec(ctx, `
		insert into kb_group_members (kb_group_id, member_type, member_id, source)
		values ($1::uuid, 'user', $2, 'manual')
		on conflict do nothing`, groupID, userID)
	return err
}

func (s *Store) RemoveUserFromKBGroupByID(ctx context.Context, groupID, userID string) error {
	tag, err := s.Pool.Exec(ctx, `
		delete from kb_group_members
		where kb_group_id=$1::uuid and member_type='user' and member_id=$2`, groupID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

var ErrLastAdmin = errors.New("cannot remove the last platform admin")

// RemoveUserFromKBGroupGuarded prevents locking every admin out of kb-admins.
func (s *Store) RemoveUserFromKBGroupGuarded(ctx context.Context, groupID, userID string) error {
	groups, err := s.ListAdminGroups(ctx)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if g.ID == groupID && g.Name == "kb-admins" {
			contains := false
			for _, m := range g.Members {
				if m == userID {
					contains = true
				}
			}
			if contains && len(g.Members) <= 1 {
				return ErrLastAdmin
			}
			break
		}
	}
	return s.RemoveUserFromKBGroupByID(ctx, groupID, userID)
}
