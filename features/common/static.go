// Package common holds the base layout and static assets shared by every
// feature's views.
package common

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFS embed.FS

// StaticHandler serves /static/* (Tailwind CSS from docs/base_template,
// Font Awesome and HTMX 2).
func StaticHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix("/static/", http.FileServer(http.FS(sub)))
}
