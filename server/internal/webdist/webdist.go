// Package webdist embeds the built front-end so the production binary can
// serve the SPA. The dist directory only holds .gitkeep in a clean checkout,
// so HasIndex reports false and the server falls back to API-only mode.
package webdist

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var FS embed.FS

// HasIndex reports whether an index.html was embedded into the binary.
func HasIndex() bool {
	_, err := fs.Stat(FS, "dist/index.html")
	return err == nil
}

// Assets returns the embedded dist directory as a filesystem rooted at dist.
func Assets() (fs.FS, error) {
	return fs.Sub(FS, "dist")
}
