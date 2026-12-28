// Package migrations embeds the SQL schema migrations used by the server and
// integration tests. Apply them in lexical filename order.
package migrations

import "embed"

// FS contains the ordered *.sql migrations for the knowledge base database.
//
//go:embed *.sql
var FS embed.FS
