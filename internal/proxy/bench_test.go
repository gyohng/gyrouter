package proxy

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// BenchmarkStream asks for one short stream straight from the fake upstream, and through
// gyrouter piped and translated: the difference between them is what gyrouter adds.
func BenchmarkStream(b *testing.B) {
	const body = `{"model":"one","stream":true,"messages":[{"role":"user","content":"hi"}]}`

	cases := []struct {
		name   string
		direct bool
		apis   []string // the upstream's, when it is not chat
		answer []string
	}{
		{name: "direct", direct: true, answer: chatStream},
		{name: "piped", answer: chatStream},
		{name: "translated", apis: []string{"messages"}, answer: messagesStream},
	}

	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			w := newWorld(b, func(cfg *config.Config) {
				if c.apis != nil {
					cfg.Credentials[0].APIs = c.apis
				}
			})
			w.plays["a/m"] = []http.HandlerFunc{events(c.answer...)}

			url := w.api.URL
			if c.direct {
				url = w.up.URL
			}

			var first time.Duration

			for b.Loop() {
				first += stream(b, url+"/v1/chat/completions", body)

				w.mu.Lock()
				w.got = w.got[:0]
				w.mu.Unlock()
			}

			b.ReportMetric(float64(first.Nanoseconds())/float64(b.N), "ns/first-byte")
		})
	}
}

// stream asks url for body and reads the answer to its end; it returns the time to the
// answer's first byte.
func stream(b *testing.B, url, body string) time.Duration {
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer gy-all")

	start := time.Now()

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		b.Fatal(err)
	}
	defer res.Body.Close()

	if _, err := io.ReadFull(res.Body, make([]byte, 1)); err != nil || res.StatusCode != 200 {
		b.Fatalf("status %d: %v", res.StatusCode, err)
	}

	first := time.Since(start)
	io.Copy(io.Discard, res.Body)

	return first
}
