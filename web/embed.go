// Package webui embeds the production Vite build of the knowledge-base UI.
package webui

import "embed"

// Dist is the built SPA. Run `npm run build` in web/ before compiling the Go
// server; source maps and test artifacts are intentionally not shipped.
//
//go:embed dist
var Dist embed.FS
