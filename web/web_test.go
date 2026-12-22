package web

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPages(t *testing.T) {
	scripts, _ := fs.Glob(embedded, "dist/assets/*.js")
	if len(scripts) == 0 {
		t.Skip("the pages are not built")
	}

	const kept, asked = "public, max-age=31536000, immutable", "no-cache"

	pages := Pages()
	script := strings.TrimPrefix(scripts[0], "dist")

	for _, tt := range []struct {
		path, accepts string
		status        int
		caching       string
		encoding      string
	}{
		{"/", "gzip", 200, asked, ""},
		{"/models", "", 200, asked, ""},
		{script, "gzip, br", 200, kept, "gzip"},
		{script, "", 200, kept, ""},
		{"/assets/gone.js", "gzip", 404, "", ""},
	} {
		r := httptest.NewRequest("GET", tt.path, nil)
		r.Header.Set("Accept-Encoding", tt.accepts)

		w := httptest.NewRecorder()
		pages.ServeHTTP(w, r)

		h := w.Header()
		if w.Code != tt.status || h.Get("Cache-Control") != tt.caching ||
			h.Get("Content-Encoding") != tt.encoding {
			t.Errorf("%s: %d %v", tt.path, w.Code, h)
		}

		if h.Get("Content-Encoding") == "" {
			continue
		}

		z, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}

		got, err := io.ReadAll(z)
		want, _ := embedded.ReadFile("dist" + tt.path)
		if err != nil || string(got) != string(want) {
			t.Errorf("%s does not unzip to the file: %v", tt.path, err)
		}
	}
}
