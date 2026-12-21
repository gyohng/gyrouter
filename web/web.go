// Package web is the admin UI: Quasar builds it into dist, and it is embedded here.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
)

//go:embed all:dist
var embedded embed.FS

// Pages serves the app's files, and its index for every other path: the routes are the
// browser's own, and a reload of one must find the page. The index is never cached, so a
// tab opened before an upgrade finds the new files when it reloads; a file that is not
// there is a 404, not the index.
func Pages() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is named in the embed above
	}

	files := http.FileServerFS(dist)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Ext(r.URL.Path) != "" {
			files.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, dist, "index.html")
	})
}
