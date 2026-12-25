// Package web is the admin UI: Quasar builds it into dist, and it is embedded here.
package web

import (
	"bytes"
	"compress/gzip"
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// Pages serves the app's files, and its index for every other path: the routes are the
// browser's own, and a reload of one must find the page. The index is never cached, so a
// tab opened before an upgrade finds the new files when it reloads; a file that is not
// there is a 404, not the index. The assets carry a hash of what they hold in their names,
// so a browser asks for each once.
func Pages() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is named in the embed above
	}

	files := http.FileServerFS(dist)
	zipped := zip(dist)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		name := strings.TrimPrefix(r.URL.Path, "/")

		if path.Ext(name) == "" {
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, dist, "index.html")
			return
		}

		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			w.Header().Set("Vary", "Accept-Encoding")
		}

		small, ok := zipped[name]
		if !ok || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			files.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(small)
	})
}

// zip is the scripts and styles, compressed, by name. The fonts come compressed.
func zip(dist fs.FS) map[string][]byte {
	zipped := map[string][]byte{}

	for _, pattern := range []string{"assets/*.js", "assets/*.css"} {
		names, _ := fs.Glob(dist, pattern) // fails only on a bad pattern

		for _, name := range names {
			data, err := fs.ReadFile(dist, name)
			if err != nil {
				panic(err) // it is in the binary
			}

			var b bytes.Buffer
			z := gzip.NewWriter(&b)
			z.Write(data)
			z.Close()

			zipped[name] = b.Bytes()
		}
	}

	return zipped
}
