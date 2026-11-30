// Package console exposes the pre-built admin console SPA via embed.FS.
package console

import "embed"

//go:embed dist
var FS embed.FS
