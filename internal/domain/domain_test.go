package domain

import "testing"

func group(id string) Grant {
	return Grant{Kind: SubjectGroup, ID: id}
}

func user(id string) Grant {
	return Grant{Kind: SubjectUser, ID: id}
}

func activeInheritedDoc() DocumentAccess {
	return DocumentAccess{
		ID:              "doc-1",
		Status:          StatusActive,
		ACLMode:         ACLInherit,
		SpaceDefaultACL: []Grant{group("all-employees")},
		Owner:           group("compute"),
		Creator:         "alice",
	}
}

func allowAllValid() SourceACL {
	return SourceACL{Valid: true, AllowAll: true}
}

func TestInheritedPolicyAllowsCurrentGroupMember(t *testing.T) {
	p := Principal{ID: "alice", GroupIDs: []GroupID{"all-employees"}}
	d := activeInheritedDoc()
	dec := EvaluateRead(p, d, allowAllValid())
	if !dec.Allowed || !dec.Searchable {
		t.Fatalf("expected allowed and searchable, got %+v", dec)
	}
	if dec.Reason != ReasonAllowed {
		t.Fatalf("reason = %q, want %q", dec.Reason, ReasonAllowed)
	}
}

func TestInheritedPolicyDeniesNonMember(t *testing.T) {
	p := Principal{ID: "bob", GroupIDs: []GroupID{"storage"}}
	dec := EvaluateRead(p, activeInheritedDoc(), allowAllValid())
	if dec.Allowed || dec.Searchable {
		t.Fatalf("non-member must not be allowed, got %+v", dec)
	}
	if dec.Reason != ReasonPolicyDenied {
		t.Fatalf("reason = %q, want %q", dec.Reason, ReasonPolicyDenied)
	}
}

func TestRestrictedReplacesSpaceDefaultAndDoesNotUnion(t *testing.T) {
	// A member of the space-wide group does NOT pass the document override.
	p := Principal{ID: "alice", GroupIDs: []GroupID{"all-employees"}}
	d := activeInheritedDoc()
	d.ACLMode = ACLRestricted
	d.DocumentACL = []Grant{group("compute")}
	dec := EvaluateRead(p, d, allowAllValid())
	if dec.Allowed {
		t.Fatal("restricted ACL must replace (not union with) the space default")
	}
	if dec.Reason != ReasonPolicyDenied {
		t.Fatalf("reason = %q, want %q", dec.Reason, ReasonPolicyDenied)
	}

	p2 := Principal{ID: "carol", GroupIDs: []GroupID{"compute"}}
	dec2 := EvaluateRead(p2, d, allowAllValid())
	if !dec2.Allowed || !dec2.Searchable {
		t.Fatalf("member of restricted group should be allowed, got %+v", dec2)
	}
}

func TestKBCannotWidenSourceACL(t *testing.T) {
	// Restricted ACL names the principal, but source ACL denies them.
	p := Principal{ID: "dave", GroupIDs: []GroupID{"compute"}}
	d := activeInheritedDoc()
	d.ACLMode = ACLRestricted
	d.DocumentACL = []Grant{group("compute")}
	src := SourceACL{
		Valid:  true,
		Groups: []GroupID{"source-only-group"},
	}
	dec := EvaluateRead(p, d, src)
	if dec.Allowed {
		t.Fatal("KB policy must not grant access the source ACL denies")
	}
	if dec.Reason != ReasonSourceDenied {
		t.Fatalf("reason = %q, want %q", dec.Reason, ReasonSourceDenied)
	}
}

func TestInvalidSourceACLFailsClosed(t *testing.T) {
	p := Principal{ID: "alice", GroupIDs: []GroupID{"all-employees", "compute"}}
	d := activeInheritedDoc()
	dec := EvaluateRead(p, d, SourceACL{Valid: false, AllowAll: true})
	if dec.Allowed {
		t.Fatal("invalid source ACL must deny even when allow_all is set")
	}
	if dec.Reason != ReasonSourceInvalid {
		t.Fatalf("reason = %q, want %q", dec.Reason, ReasonSourceInvalid)
	}
}

func TestSourceACLDirectUserAndGroup(t *testing.T) {
	p := Principal{ID: "alice", GroupIDs: []GroupID{"all-employees"}}
	d := activeInheritedDoc()
	src := SourceACL{Valid: true, Users: []UserID{"alice"}}
	if !EvaluateRead(p, d, src).Allowed {
		t.Fatal("explicit source user should be allowed")
	}
	p2 := Principal{ID: "bob", GroupIDs: []GroupID{"all-employees", "source-team"}}
	src2 := SourceACL{Valid: true, Groups: []GroupID{"source-team"}}
	if !EvaluateRead(p2, d, src2).Allowed {
		t.Fatal("explicit source group should be allowed")
	}
}

func TestDraftVisibleOnlyToOwnerCreatorAndAdmin(t *testing.T) {
	d := activeInheritedDoc()
	d.Status = StatusDraft

	creator := Principal{ID: "alice"}
	if dec := EvaluateRead(creator, d, allowAllValid()); !dec.Allowed || dec.Reason != ReasonDraftOwner {
		t.Fatalf("creator should see draft, got %+v", dec)
	}
	ownerMember := Principal{ID: "carol", GroupIDs: []GroupID{"compute"}}
	if dec := EvaluateRead(ownerMember, d, allowAllValid()); !dec.Allowed {
		t.Fatalf("owner-group member should see draft, got %+v", dec)
	}
	random := Principal{ID: "bob", GroupIDs: []GroupID{"all-employees"}}
	if dec := EvaluateRead(random, d, allowAllValid()); dec.Allowed || dec.Reason != ReasonDraftDenied {
		t.Fatalf("unrelated member must not see draft, got %+v", dec)
	}
	admin := Principal{ID: "root", IsAdmin: true}
	if dec := EvaluateRead(admin, d, SourceACL{Valid: false}); !dec.Allowed {
		t.Fatalf("admin should see drafts, got %+v", dec)
	}
}

func TestDeprecatedReadableButNotDefaultSearchable(t *testing.T) {
	d := activeInheritedDoc()
	d.Status = StatusDeprecated
	p := Principal{ID: "alice", GroupIDs: []GroupID{"all-employees"}}
	read := EvaluateRead(p, d, allowAllValid())
	if !read.Allowed {
		t.Fatalf("deprecated doc should remain readable by link, got %+v", read)
	}
	search := EvaluateSearch(p, d, allowAllValid())
	if search.Allowed || search.Searchable {
		t.Fatalf("deprecated doc must be excluded from default search, got %+v", search)
	}
	if search.Reason != ReasonNotSearchable {
		t.Fatalf("reason = %q, want %q", search.Reason, ReasonNotSearchable)
	}
}

func TestSourceDeletedAlwaysDenied(t *testing.T) {
	d := activeInheritedDoc()
	d.Status = StatusSourceDeleted
	admin := Principal{ID: "root", IsAdmin: true}
	if dec := EvaluateRead(admin, d, allowAllValid()); dec.Allowed {
		t.Fatal("source_deleted document must never be returned")
	}
}

func TestUnknownACLModeFailClosed(t *testing.T) {
	d := activeInheritedDoc()
	d.ACLMode = ACLMode("something-new")
	p := Principal{ID: "alice", GroupIDs: []GroupID{"all-employees"}}
	if dec := EvaluateRead(p, d, allowAllValid()); dec.Allowed {
		t.Fatalf("unknown ACL mode must deny, got %+v", dec)
	}
}

func TestAdminIsSuperuser(t *testing.T) {
	admin := Principal{ID: "root", IsAdmin: true}
	dec := EvaluateRead(admin, activeInheritedDoc(), SourceACL{Valid: false})
	if !dec.Allowed {
		t.Fatalf("admin is a superuser for existing docs, got %+v", dec)
	}
}
