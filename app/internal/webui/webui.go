// Package webui serves the embedded single-page dashboard. The assets are
// plain HTML/CSS/JS (no build step) baked into the binary via go:embed.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var files embed.FS

// Handler returns a file server for the embedded dashboard assets.
func Handler() http.Handler {
	sub, err := fs.Sub(files, "static")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(sub))
}
