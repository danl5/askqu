// Package domain contains the core identities and access vocabulary of the
// team knowledge base. It deliberately has no dependency on storage or HTTP.
package domain

import "time"

type (
	UserID     string
	GroupID    string
	DocumentID string
	SpaceID    string
)

// Principal is an authenticated caller. GroupIDs is the caller's current,
// effective KBGroup membership (transitive groups are already expanded).
type Principal struct {
	ID                 UserID
	Email              string
	GroupIDs           []GroupID
	IsAdmin            bool
	MustChangePassword bool
}

// HasGroup reports whether the principal is currently in group.
func (p Principal) HasGroup(group GroupID) bool {
	for _, g := range p.GroupIDs {
		if g == group {
			return true
		}
	}
	return false
}

type SubjectKind string

const (
	SubjectUser  SubjectKind = "user"
	SubjectGroup SubjectKind = "group"
)

// Grant is a single principal in an allow-list.
type Grant struct {
	Kind SubjectKind
	ID   string
}

// SourceACL is the effective permission snapshot computed by a source
// connector. Valid=false means we could not establish the source permission:
// the only safe answer is deny.
type SourceACL struct {
	Valid      bool
	AllowAll   bool
	Users      []UserID
	Groups     []GroupID
	ComputedAt time.Time
}

// Allows reports whether the source permits principal. An invalid or
// unresolved snapshot never allows anyone.
func (s SourceACL) Allows(p Principal) bool {
	if !s.Valid {
		return false
	}
	if s.AllowAll {
		return true
	}
	for _, u := range s.Users {
		if u == p.ID {
			return true
		}
	}
	for _, g := range s.Groups {
		if p.HasGroup(g) {
			return true
		}
	}
	return false
}

type Status string

const (
	StatusDraft         Status = "draft"
	StatusActive        Status = "active"
	StatusDeprecated    Status = "deprecated"
	StatusSuperseded    Status = "superseded"
	StatusSourceDeleted Status = "source_deleted"
)

type ACLMode string

const (
	ACLInherit    ACLMode = "inherit"
	ACLRestricted ACLMode = "restricted"
)

// DocumentAccess is the subset of a document needed for an authorization
// decision. Owner/Creator are used for draft visibility; they do not bypass
// the source-ACL intersection for published documents.
type DocumentAccess struct {
	ID              DocumentID
	Status          Status
	ACLMode         ACLMode
	SpaceDefaultACL []Grant // used when ACLMode == inherit
	DocumentACL     []Grant // used when ACLMode == restricted; replaces default
	Owner           Grant
	Creator         UserID
}

// Decision is the result of an authorization check. Reason is a stable,
// non-sensitive code suitable for audit and tests (not for end-user display).
type Decision struct {
	Allowed    bool
	Searchable bool
	Reason     string
}

const (
	ReasonAdmin         = "admin"
	ReasonSourceInvalid = "source_acl_invalid"
	ReasonSourceDenied  = "source_acl_denied"
	ReasonPolicyDenied  = "kb_policy_denied"
	ReasonDraftOwner    = "draft_owner"
	ReasonDraftDenied   = "draft_denied"
	ReasonSourceDeleted = "source_deleted"
	ReasonNotSearchable = "not_searchable_in_default_scope"
	ReasonAllowed       = "allowed"
)

func (g Grant) matches(p Principal) bool {
	switch g.Kind {
	case SubjectUser:
		return p.ID == UserID(g.ID)
	case SubjectGroup:
		return p.HasGroup(GroupID(g.ID))
	default:
		return false
	}
}

func anyGrant(grants []Grant, p Principal) bool {
	for _, g := range grants {
		if g.matches(p) {
			return true
		}
	}
	return false
}

func isOwnerOrCreator(d DocumentAccess, p Principal) bool {
	if d.Creator != "" && d.Creator == p.ID {
		return true
	}
	return d.Owner.matches(p)
}

// EvaluateRead answers "may this principal read this document at all?".
// It is used for direct reads, outline, list and every other content path.
//
// Rules, in order:
//  1. admins can read everything except source_deleted;
//  2. drafts are visible only to creator/owner/admin;
//  3. source ACL must allow the principal;
//  4. KB ACL is inherit(space default) OR restricted(doc allow-list, which
//     replaces the space default and is never unioned with it);
//  5. unknown ACL modes and invalid source snapshots deny (fail-closed).
func EvaluateRead(p Principal, d DocumentAccess, src SourceACL) Decision {
	if d.Status == StatusSourceDeleted {
		return Decision{Reason: ReasonSourceDeleted}
	}
	if p.IsAdmin {
		ok := d.Status != StatusSourceDeleted
		if ok {
			return Decision{Allowed: true, Searchable: d.Status == StatusActive, Reason: ReasonAdmin}
		}
	}
	if d.Status == StatusDraft {
		if isOwnerOrCreator(d, p) {
			return Decision{Allowed: true, Reason: ReasonDraftOwner}
		}
		return Decision{Reason: ReasonDraftDenied}
	}
	if !src.Allows(p) {
		reason := ReasonSourceDenied
		if !src.Valid {
			reason = ReasonSourceInvalid
		}
		return Decision{Reason: reason}
	}

	var policyOK bool
	switch d.ACLMode {
	case ACLInherit:
		policyOK = anyGrant(d.SpaceDefaultACL, p)
	case ACLRestricted:
		policyOK = anyGrant(d.DocumentACL, p)
	default:
		policyOK = false
	}
	if !policyOK {
		return Decision{Reason: ReasonPolicyDenied}
	}
	searchable := d.Status == StatusActive
	reason := ReasonAllowed
	if !searchable {
		reason = ReasonNotSearchable
	}
	return Decision{Allowed: true, Searchable: searchable, Reason: reason}
}

// EvaluateSearch is EvaluateRead plus the default-search requirement that
// only active documents enter retrieval. Deprecated/superseded documents can
// still be read by direct link when EvaluateRead allows it, but are excluded
// from the normal search scope.
func EvaluateSearch(p Principal, d DocumentAccess, src SourceACL) Decision {
	dec := EvaluateRead(p, d, src)
	if dec.Allowed && d.Status != StatusActive {
		dec.Allowed = false
		dec.Searchable = false
		if dec.Reason == ReasonAllowed || dec.Reason == ReasonDraftOwner {
			dec.Reason = ReasonNotSearchable
		}
	}
	return dec
}

// CanManage reports whether p may change a document's governance fields
// (visibility, owner, lifecycle, metadata). Admins can manage everything;
// otherwise the creator or the document's owner user/group may manage it.
// This is separate from read permission: being able to manage a document does
// not implicitly bypass the source-ACL intersection for reading its content.
func CanManage(p Principal, d DocumentAccess) bool {
	if p.IsAdmin {
		return true
	}
	if d.Creator != "" && p.ID == d.Creator {
		return true
	}
	return d.Owner.matches(p)
}

// DocumentType and FreshnessPolicy are shared vocabulary used by metadata
// and search. Keep taxonomy small; unknown types are allowed for UI editing
// but should be normalised by the taxonomy validator.
type DocumentType string

const (
	TypeReference  DocumentType = "reference"
	TypeHowTo      DocumentType = "howto"
	TypeRunbook    DocumentType = "runbook"
	TypeADR        DocumentType = "adr"
	TypeFAQ        DocumentType = "faq"
	TypePostmortem DocumentType = "postmortem"
	TypeNote       DocumentType = "note"
)

type FreshnessPolicy string

const (
	FreshnessEvergreen       FreshnessPolicy = "evergreen"
	FreshnessReviewOnSignal  FreshnessPolicy = "review_on_signal"
	FreshnessScheduledReview FreshnessPolicy = "scheduled_review"
)

// SourceKind identifies where a document originates. Native documents are
// authored in the knowledge-base UI; github and confluence are imported.
type SourceKind string

const (
	SourceGitHub     SourceKind = "github"
	SourceConfluence SourceKind = "confluence"
	SourceNative     SourceKind = "native"
)

// Document is the storage-facing document shape; store can map it to columns.
// It intentionally omits permissions so an authorization helper cannot be
// accidentally called with stale embedded ACL data.
type Document struct {
	ID          DocumentID
	SpaceID     SpaceID
	Kind        SourceKind
	ExternalID  string
	SourceURL   string
	Title       string
	Summary     string
	DocType     DocumentType
	Domain      []string
	Audience    []string
	AppliesTo   []string
	Owner       Grant
	Creator     UserID
	Status      Status
	ACLMode     ACLMode
	Freshness   FreshnessPolicy
	ContentHash string
	UpdatedAt   time.Time
}
