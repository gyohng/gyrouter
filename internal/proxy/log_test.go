package proxy

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/store"
)

// logged waits for the log to hold n rows — the writer gets to them within a quarter of
// a second — and returns them, the newest first.
func (w *world) logged(n int) []store.Request {
	w.t.Helper()

	for range 200 {
		rows, err := w.store.Requests(store.Query{})
		if err != nil {
			w.t.Fatal(err)
		}

		if len(rows) == n {
			return rows
		}

		time.Sleep(10 * time.Millisecond)
	}

	w.t.Fatalf("the log never held %d rows", n)

	return nil
}

func TestLogged(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models[0].Meta.Price = config.Price{Input: 2, Output: 10}
	})

	w.plays["a/m"] = []http.HandlerFunc{reply(429, `{"error":{"message":"Rate limit reached"}}`, "Retry-After", "45")}

	began := w.post("/v1/chat/completions", ask).header.Get("X-Gyrouter-Began")
	w.post("/v1/chat/completions", `{"model":"one","messages":[],"stream":true}`)

	w.plays["b/m"] = []http.HandlerFunc{reply(429, `{"error":{"message":"Rate limit reached"}}`)}
	w.post("/v1/chat/completions", ask)

	rows := w.logged(3)
	failed, streamed, first := rows[0], rows[1], rows[2]

	if began != fmt.Sprint(first.TS) {
		t.Errorf("the client was told it began at %q, the log says %d", began, first.TS)
	}

	want := store.Request{
		ID: 1, TS: first.TS, Key: "k1", Model: "one", Served: "one", Credential: "b", Upstream: "m",
		API: "chat", Status: 200, Attempts: 2, Trace: first.Trace, TTFT: first.TTFT,
		Duration: first.Duration, Input: 5, Output: 2, Cost: 0.00003, Client: "127.0.0.1",
		Speed: first.Speed,
	}
	if fmt.Sprint(first) != fmt.Sprint(want) {
		t.Errorf("logged %+v\nwant   %+v", first, want)
	}

	if time.Since(time.UnixMilli(first.TS)) > time.Minute || first.TTFT > first.Duration {
		t.Errorf("arrived %v, first byte after %d ms of %d", time.UnixMilli(first.TS), first.TTFT, first.Duration)
	}

	// The next request goes past the one that cools down, and says so.
	past := `[{"model":"one","id":"a","credential":"account a","upstream":"m","skipped":true,"class":"rate_limit","wait":"45s"`
	if !strings.HasPrefix(string(streamed.Trace), past) {
		t.Errorf("the trace does not begin with who was skipped: %s", streamed.Trace)
	}

	trace := string(first.Trace)
	for _, part := range []string{
		`"credential":"account a"`, `"class":"rate_limit"`, `"status":429`, `"wait":"45s"`,
		`"note":"Rate limit reached"`, `"credential":"account b"`,
	} {
		if !strings.Contains(trace, part) {
			t.Errorf("the trace lacks %s: %s", part, trace)
		}
	}

	if !streamed.Stream || streamed.Attempts != 2 || streamed.Credential != "b" {
		t.Errorf("the stream was logged as %+v", streamed)
	}

	if failed.Status != 429 || failed.Error != "rate_limit" || failed.Served != "" || failed.Cost != 0 ||
		failed.Credential != "b" || failed.Upstream != "m" {
		t.Errorf("the failure was logged as %+v", failed)
	}

	kept, err := w.store.Bodies(1)
	if err != nil || kept == nil {
		t.Fatal(kept, err)
	}

	for what, got := range map[string][2]string{
		"request":  {string(kept.Request), ask},
		"sent":     {string(kept.Sent), `{"model":"m","messages":[{"role":"user","content":"hi"}]}`},
		"received": {string(kept.Received), `"content":"from b"`},
		"response": {string(kept.Response), `"content":"from b"`},
	} {
		if !strings.Contains(got[0], got[1]) {
			t.Errorf("%s was kept as %s", what, got[0])
		}
	}

	if kept, _ := w.store.Bodies(3); !strings.Contains(string(kept.Response), "Rate limit reached") {
		t.Errorf("of the failure the client's answer was kept as %s", kept.Response)
	}
}

// An account that is waited for has not fallen back, whatever cools behind it.
func TestLoggedAfterWait(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Policies[0].Wait = config.Duration(5 * time.Second)
	})

	const said = `{"error":{"message":"Rate limit reached"}}`
	w.plays["a/m"] = []http.HandlerFunc{reply(429, said, "Retry-After", "1")}
	w.plays["b/m"] = []http.HandlerFunc{reply(429, said, "Retry-After", "60")}
	w.post("/v1/chat/completions", ask)

	delete(w.plays, "a/m")
	w.post("/v1/chat/completions", ask)

	if row := w.logged(2)[0]; row.Credential != "a" || row.Attempts != 1 {
		t.Errorf("logged as %+v", row)
	}
}

func TestCost(t *testing.T) {
	used := dialect.Usage{Input: 1e6, CacheRead: 1e6, CacheWrite: 1e6}

	for _, c := range []struct {
		price config.Price
		want  float64
	}{
		{config.Price{Input: 2, CacheRead: 0.5, CacheWrite: 3}, 5.5},
		{config.Price{Input: 2}, 6},
		{config.Price{}, 0},
	} {
		if got := cost(used, c.price); got != c.want {
			t.Errorf("at %+v it cost %v, not %v", c.price, got, c.want)
		}
	}
}

func TestBodiesOff(t *testing.T) {
	w := newWorld(t, func(c *config.Config) { c.Settings.Log.Bodies = false })

	w.post("/v1/chat/completions", ask)
	w.logged(1)

	if kept, err := w.store.Bodies(1); kept != nil || err != nil {
		t.Errorf("kept %+v, %v", kept, err)
	}
}

// What is not text is noted in the log, not kept.
func TestFormLogged(t *testing.T) {
	w := newWorld(t, nil)
	w.plays["a/m"] = []http.HandlerFunc{reply(200, "ID3\x00\x00", "Content-Type", "audio/mpeg")}

	body := "--x\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\none\r\n--x--\r\n"
	w.post("/v1/audio/transcriptions", body, "Content-Type", "multipart/form-data; boundary=x")
	w.logged(1)

	kept, _ := w.store.Bodies(1)
	if string(kept.Request) != "<multipart/form-data>" || string(kept.Sent) != "<multipart/form-data>" ||
		string(kept.Received) != "<audio/mpeg>" || string(kept.Response) != "<audio/mpeg>" {
		t.Errorf("kept %q %q %q %q", kept.Request, kept.Sent, kept.Received, kept.Response)
	}
}

// A refusal is kept without a content type to say that it is text.
func TestRefusalLogged(t *testing.T) {
	w := newWorld(t, nil)
	w.plays["a/solo"] = []http.HandlerFunc{func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Content-Type"] = nil
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, "unauthorized")
	}}

	w.post("/v1/chat/completions", strings.Replace(ask, `"one"`, `"folder/solo"`, 1))
	w.logged(1)

	if kept, _ := w.store.Bodies(1); string(kept.Received) != "unauthorized" {
		t.Errorf("the refusal was kept as %q", kept.Received)
	}
}

func TestUsageOfTheAnswerOnly(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		for i := range c.Credentials {
			c.Credentials[i].APIs = []string{"chat"} // a messages client is translated
		}
	})

	w.plays["a/m"] = []http.HandlerFunc{events(
		sse("", `{"choices":[],"usage":{"prompt_tokens":900,"completion_tokens":0,`+
			`"prompt_tokens_details":{"cached_tokens":800}}}`),
		sse("", `{"error":{"message":"The server is busy"}}`))}
	w.plays["b/m"] = []http.HandlerFunc{events(chatStream...)}

	w.post("/v1/messages", `{"model":"one","max_tokens":9,"stream":true,`+
		`"messages":[{"role":"user","content":"hi"}]}`)

	// a counted 800 read from its cache before it failed; b, which answered, read none.
	if row := w.logged(1)[0]; row.Credential != "b" || row.Input != 5 || row.CacheRead != 0 {
		t.Errorf("logged %s with %d in, %d cached", row.Credential, row.Input, row.CacheRead)
	}
}

func TestImageUsage(t *testing.T) {
	const usage = `"usage":{"input_tokens":50,"output_tokens":40,"total_tokens":90}`

	stream := []string{
		sse("image_generation.partial_image", `{"b64_json":"AA"}`),
		sse("image_generation.completed", `{"b64_json":"AAAA",`+usage+`}`),
	}

	w := newWorld(t, nil)
	w.plays["a/m"] = []http.HandlerFunc{reply(200, `{"data":[],`+usage+`}`), events(stream...)}

	w.post("/v1/images/generations", `{"model":"one","prompt":"a cat"}`)
	got := w.post("/v1/images/generations", `{"model":"one","prompt":"a cat","stream":true}`)

	if want := strings.Join(stream, ""); got.body != want {
		t.Errorf("client got %q\nwant       %q", got.body, want)
	}

	if got.header.Get("X-Accel-Buffering") != "no" {
		t.Error("nginx may hold the stream back")
	}

	for _, row := range w.logged(2) {
		if row.Input != 50 || row.Output != 40 {
			t.Errorf("logged %d in, %d out", row.Input, row.Output)
		}
	}
}

// A request is logged with whom its error came from, and one that nobody was asked with nobody.
func TestLoggedWith(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		for i := range c.Credentials {
			c.Credentials[i].APIs = []string{"chat"} // which counts no tokens: it is estimated
		}
	})

	w.post("/v1/messages/count_tokens", ask)
	if row := w.logged(1)[0]; row.Status != 200 || row.Credential != "" || row.Attempts != 0 {
		t.Errorf("an estimate was logged as %+v", row)
	}

	w.plays["a/m"] = []http.HandlerFunc{reply(400, `{"error":{"message":"messages is required"}}`)}
	w.plays["b/m"] = []http.HandlerFunc{reply(429, `{"error":{"message":"Rate limit reached"}}`)}

	w.post("/v1/chat/completions", ask)
	if row := w.logged(2)[0]; row.Error != "request" || row.Credential != "a" {
		t.Errorf("a refusal was logged as %+v", row)
	}

	ctx, leave := context.WithCancel(t.Context())
	w.plays["a/m"] = []http.HandlerFunc{reply(400, `{"error":{"message":"messages is required"}}`)}
	w.plays["b/m"] = []http.HandlerFunc{func(_ http.ResponseWriter, r *http.Request) {
		leave()
		<-r.Context().Done()
	}}
	w.s.Router.Reset("b")

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, w.api.URL+"/v1/chat/completions",
		strings.NewReader(ask))
	req.Header.Set("Authorization", "Bearer gy-all")
	http.DefaultClient.Do(req)

	if row := w.logged(3)[0]; row.Error != "cancelled" || row.Credential != "b" {
		t.Errorf("one the client left was logged as %+v", row)
	}
}
