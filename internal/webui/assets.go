package webui

import (
	"embed"
	"io/fs"
	"net/http"
)

// Templates and static assets ship inside the binary (ADR 0013 I-5;
// precedent: migrations/embed.go). htmx is vendored and pinned — see
// static/htmx.min.js (v2.0.4, sha256
// e209dda5c8235479f3166defc7750e1dbcd5a5c1808b7792fc2e6733768fb447).
//
//go:embed all:templates static
var assets embed.FS

func staticHandler() http.Handler {
	static, err := fs.Sub(assets, "static")
	if err != nil {
		panic("webui: embedded static assets missing: " + err.Error())
	}
	server := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Assets change only with the binary; cache for a day.
		w.Header().Set("Cache-Control", "public, max-age=86400")
		server.ServeHTTP(w, r)
	})
}
