// Command kbadmin provisions the first pilot users/groups and prints a
// personal access token for the bootstrap admin. It is intentionally a
// one-shot operator command, not an HTTP endpoint; the raw token is only
// printed to stdout and stored as a SHA-256 hash in PostgreSQL.
//
//	KB_DATABASE_URL=... go run ./cmd/kbadmin \
//	  -user admin -email admin@example.com -admin -groups compute,storage \
//	  -token-name bootstrap -token-days 30
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"teamkb/internal/store"
)

func main() {
	var (
		userID    = flag.String("user", "", "user id (stable principal id)")
		email     = flag.String("email", "", "user email")
		display   = flag.String("display-name", "", "display name (defaults to user id)")
		admin     = flag.Bool("admin", false, "add to kb-admins")
		groups    = flag.String("groups", "", "comma-separated extra KBGroup names")
		tokenName = flag.String("token-name", "bootstrap", "personal token name; empty skips token creation")
		tokenDays = flag.Int("token-days", 30, "personal token lifetime in days")
	)
	flag.Parse()
	if *userID == "" || *email == "" {
		fmt.Fprintln(os.Stderr, "usage: kbadmin -user <id> -email <email> [-admin] [-groups a,b] [-token-name name]")
		os.Exit(2)
	}
	dsn := os.Getenv("KB_DATABASE_URL")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "KB_DATABASE_URL is required")
		os.Exit(2)
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open database:", err)
		os.Exit(1)
	}
	defer st.Close()
	if err := st.Migrate(ctx, os.Getenv("KB_MIGRATION_MAX")); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
	if _, err := st.Bootstrap(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "bootstrap:", err)
		os.Exit(1)
	}
	dn := *display
	if dn == "" {
		dn = *userID
	}
	if err := st.UpsertUser(ctx, *userID, *email, dn); err != nil {
		fmt.Fprintln(os.Stderr, "upsert user:", err)
		os.Exit(1)
	}
	if err := st.AddUserToKBGroup(ctx, *userID, "all-employees"); err != nil {
		fmt.Fprintln(os.Stderr, "add all-employees:", err)
		os.Exit(1)
	}
	if *admin {
		if err := st.AddUserToKBGroup(ctx, *userID, "kb-admins"); err != nil {
			fmt.Fprintln(os.Stderr, "add kb-admins:", err)
			os.Exit(1)
		}
	}
	for _, g := range strings.Split(*groups, ",") {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if _, err := st.EnsureGroup(ctx, g, "group created by kbadmin"); err != nil {
			fmt.Fprintln(os.Stderr, "ensure group:", g, err)
			os.Exit(1)
		}
		if err := st.AddUserToKBGroup(ctx, *userID, g); err != nil {
			fmt.Fprintln(os.Stderr, "add group:", g, err)
			os.Exit(1)
		}
	}
	out := map[string]any{"user_id": *userID, "email": *email, "admin": *admin}
	if *tokenName != "" {
		raw, info, err := st.CreateAPIToken(ctx, *userID, *tokenName, *tokenDays)
		if err != nil {
			fmt.Fprintln(os.Stderr, "create token:", err)
			os.Exit(1)
		}
		out["token"] = raw // shown once; intentionally not logged to a server
		out["token_info"] = info
	}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
}
