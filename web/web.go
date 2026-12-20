// Package web is the admin UI: Quasar builds it into dist, and it is embedded here.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// Pages serves the app's files, and its index for every other path: the routes are the
// browser's own, and a reload of one must find the page.
func Pages() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is named in the embed above
	}

	files := http.FileServerFS(dist)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := fs.Stat(dist, strings.TrimPrefix(r.URL.Path, "/"))
		if err == nil || r.URL.Path == "/" {
			files.ServeHTTP(w, r)
			return
		}

		http.ServeFileFS(w, r, dist, "index.html")
	})
}
