package proxy

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/route"
)

func TestKeyLimits(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Keys = append(c.Keys,
			config.Key{ID: "k4", Name: "slow", Key: "gy-slow", Enabled: true, Rate: 2},
			config.Key{ID: "k5", Name: "small", Key: "gy-small", Enabled: true, Daily: 10})
	})

	ask := func(key, path string) answer {
		return w.post(path, `{"model":"one","messages":[]}`, "Authorization", "Bearer "+key)
	}

	// Two a minute; a count of tokens is free, and another key has its own.
	for i, want := range []int{200, 200, 429} {
		if got := ask("gy-slow", "/v1/chat/completions"); got.status != want {
			t.Errorf("request %d: %d %s", i+1, got.status, got.body)
		}
	}

	last := ask("gy-slow", "/v1/chat/completions")
	if last.header.Get("x-should-retry") != "" {
		t.Error("a minute is worth waiting for")
	}
	if wait := last.header.Get("Retry-After"); wait == "" || wait == "0" ||
		!strings.Contains(last.body, "limited to 2 a minute") {
		t.Errorf("refused with %q %s", wait, last.body)
	}

	if got := ask("gy-slow", "/v1/messages/count_tokens"); got.status != 200 {
		t.Errorf("a count: %d %s", got.status, got.body)
	}

	if got := ask("gy-all", "/v1/chat/completions"); got.status != 200 {
		t.Errorf("another key: %d %s", got.status, got.body)
	}

	// A minute on, the key may ask again.
	k := &config.Key{ID: "k4", Rate: 2}
	if f := w.s.over(k, time.Now().Add(time.Minute)); f != nil {
		t.Errorf("a minute later: %s", f.Message)
	}

	// The refusals are logged too, as nothing an upstream said.
	turned := 0
	for _, row := range w.logged(6) {
		if row.Error == "key_limit" && strings.Contains(string(row.Trace), "limited to 2 a minute") {
			turned++
		}
	}

	if turned != 2 {
		t.Errorf("%d of the requests are logged as the key's limit", turned)
	}

	// An answer takes seven tokens: the second goes past the ten, the third is refused.
	for i, want := range []int{200, 200, 429} {
		got := ask("gy-small", "/v1/chat/completions")
		if got.status != want {
			t.Errorf("request %d of the day: %d %s", i+1, got.status, got.body)
		}

		if isFinal := got.header.Get("x-should-retry") == "false"; isFinal != (want == 429) {
			t.Errorf("request %d is not to be asked again: %v", i+1, isFinal)
		}

		w.logged(7 + i) // which is where its tokens are counted
	}

	got := w.post("/v1/responses", `{"model":"one","input":"hi"}`, "Authorization", "Bearer gy-small")
	if !strings.Contains(got.body, `"type":"usage_limit_reached","code":"spend_limit_reached"`) {
		t.Errorf("Codex is told %s", got.body)
	}
}

// A conversation that is too long is told of so that each client knows to compact it.
func TestTooLong(t *testing.T) {
	const said = "Prompt exceeds max length"

	for path, want := range map[string]string{
		"/v1/messages":         said + " (capability_rejected: prompt_too_long)",
		"/v1/responses":        `"code":"context_length_exceeded"`,
		"/v1/chat/completions": `"code":"1261"`,
	} {
		w := newWorld(t, nil)
		refusal := reply(400, `{"error":{"code":"1261","message":"`+said+`"}}`)
		w.plays["a/m"] = []http.HandlerFunc{refusal}
		w.plays["b/m"] = []http.HandlerFunc{refusal}

		got := w.post(path, `{"model":"one","messages":[],"input":"hi"}`)
		if got.status != 400 || !strings.Contains(got.body, said) || !strings.Contains(got.body, want) {
			t.Errorf("%s: %d %s", path, got.status, got.body)
		}
	}
}

// A key that is switched off leaves a trace, for whoever is asked why; an unknown one none.
func TestKeyOffLogged(t *testing.T) {
	w := newWorld(t, nil)

	for _, key := range []string{"gy-wrong", "gy-off"} {
		w.post("/v1/chat/completions", `{"model":"one(high)"}`, "Authorization", "Bearer "+key)
	}

	row := w.logged(1)[0]
	if row.Status != 401 || row.Error != "key_off" || row.Model != "one" || row.Key == "" {
		t.Errorf("logged as %+v", row)
	}
}

// What is refused before any target is asked is kept as well: what was sent, and what was said.
func TestRefusedKept(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Keys = append(c.Keys, config.Key{ID: "k4", Name: "slow", Key: "gy-slow", Enabled: true, Rate: 1})
	})

	w.post("/v1/chat/completions", ask, "Authorization", "Bearer gy-slow")

	for i, tt := range []struct{ key, body, says string }{
		{"gy-off", ask, keyOff},
		{"gy-slow", ask, "limited to 1 a minute"},
		{"gy-slow", `{"model":"nope"}`, "nope does not exist"},
	} {
		got := w.post("/v1/chat/completions", tt.body, "Authorization", "Bearer "+tt.key)
		row := w.logged(i + 2)[0]

		kept, err := w.store.Bodies(row.ID)
		if err != nil || kept == nil {
			t.Fatalf("%s: kept %v, %v", tt.says, kept, err)
		}

		if string(kept.Request) != tt.body || string(kept.Response) != got.body ||
			!strings.Contains(got.body, tt.says) {
			t.Errorf("%s: kept %s and %s", tt.says, kept.Request, kept.Response)
		}
	}
}

// A model that is not there and one its key may not use are answered alike, and logged apart.
func TestNoModelLogged(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Keys = append(c.Keys, config.Key{
			ID: "k4", Name: "one", Key: "gy-one", Enabled: true, Models: []string{"one"},
		})
	})

	long := strings.Repeat("é", 300)

	for _, model := range []string{"nope", "folder/solo(high)", long} {
		got := w.post("/v1/chat/completions", `{"model":"`+model+`","messages":[]}`,
			"Authorization", "Bearer gy-one")
		if got.status != 404 || !strings.Contains(got.body, model+" does not exist") && model != long {
			t.Errorf("%.20s: %d %.200s", model, got.status, got.body)
		}
	}

	want := map[string][2]string{
		"nope":                         {"model_not_found", "the model nope does not exist"},
		"folder/solo":                  {"model_denied", "this key may not use folder/solo"},
		strings.Repeat("é", 100) + "…": {"model_not_found", "does not exist"},
		"caf\xe9":                      {"model_not_found", "the model caf\uFFFD does not exist"},
	}

	form := "--b\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\ncaf\xe9\r\n--b--\r\n"
	got := w.post("/v1/audio/transcriptions", form,
		"Authorization", "Bearer gy-one", "Content-Type", "multipart/form-data; boundary=b")
	if got.status != 404 || !strings.Contains(got.body, "the model caf\uFFFD does not exist") {
		t.Errorf("a name that is not UTF-8: %d %s", got.status, got.body)
	}

	for _, row := range w.logged(4) {
		if !row.Trace.IsValid() {
			t.Errorf("logged a broken trace: %q", row.Trace)
		}

		said := want[row.Model]
		if row.Error != said[0] || !strings.Contains(string(row.Trace), said[1]) ||
			row.Key != "k4" || row.Status != 404 {
			t.Errorf("logged %s %d %s %.300s", row.Model, row.Status, row.Error, row.Trace)
		}
	}
}

// What finds no account free is filed under the one that is away.
func TestUnaskedLogged(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models = append(c.Models, config.Model{
			ID: "alone", Targets: []config.Target{{Credential: "a", Model: "m"}},
		})
	})
	w.plays["a/m"] = []http.HandlerFunc{reply(429, `{"error":{"code":"insufficient_quota"}}`)}

	for range 2 {
		w.post("/v1/chat/completions", `{"model":"alone","messages":[]}`)
	}

	for i, row := range w.logged(2) {
		if row.Credential != "a" || row.Upstream != "m" || (row.Error == "unasked") != (row.Attempts == 0) {
			t.Errorf("row %d is logged as %+v", i, row)
		}
	}
}

func TestBusyLogged(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Credentials[0].Limit = 1
		c.Models = append(c.Models, config.Model{
			ID: "alone", Targets: []config.Target{{Credential: "a", Model: "m"}},
		})
	})

	begun, done := make(chan bool), make(chan bool)
	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		begun <- true
		<-done
		reply(200, `{"choices":[{"message":{"content":"Hi"}}]}`)(rw, r)
	}}

	const ask = `{"model":"alone","messages":[]}`

	var wg sync.WaitGroup
	wg.Go(func() { w.post("/v1/chat/completions", ask) })
	<-begun

	w.post("/v1/chat/completions", ask)
	if row := w.logged(1)[0]; row.Error != "unasked" || row.Credential != "a" {
		t.Errorf("logged as %+v", row)
	}

	close(done)
	wg.Wait()
}

// A provider without embeddings goes on being asked to chat.
func TestNoSuchPath(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models = append(c.Models, config.Model{
			ID: "alone", Targets: []config.Target{{Credential: "a", Model: "m"}},
		}, config.Model{
			ID: "level", Targets: []config.Target{{Credential: "a", Model: "l-{effort}"}},
		})
	})

	missing, answer := reply(404, `{"error":"no such path"}`),
		reply(200, `{"choices":[{"message":{"content":"Hi"}}]}`)
	w.plays["a/m"] = []http.HandlerFunc{answer, missing, answer}

	chat := func() int { return w.post("/v1/chat/completions", `{"model":"alone","messages":[]}`).status }
	embed := func() int { return w.post("/v1/embeddings", `{"model":"alone","input":"hi"}`).status }

	if got := []int{chat(), embed(), chat()}; !slices.Equal(got, []int{200, 404, 200}) {
		t.Errorf("a chat, an embedding and a chat: %v", got)
	}

	// One with a level in its name is known by the name it is set to.
	w.plays["a/l-medium"] = []http.HandlerFunc{answer, missing}
	w.post("/v1/chat/completions", `{"model":"level","messages":[]}`)

	if got := w.post("/v1/embeddings", `{"model":"level","input":"hi"}`).status; got != 404 {
		t.Errorf("an embedding by a model set to a level: %d", got)
	}

	// One that never answered may not be there at all.
	w.s.Router = route.New()
	w.plays["a/m"] = []http.HandlerFunc{missing}

	if got := []int{embed(), embed()}; !slices.Equal(got, []int{502, 429}) {
		t.Errorf("two embeddings by what is not there: %v", got)
	}
}

func TestCompact(t *testing.T) {
	const body = `{"model":"one","input":"hi"}`

	w := newWorld(t, nil)
	w.plays["a/m"] = []http.HandlerFunc{reply(404, `{"error":"no such path"}`)}
	w.plays["b/m"] = []http.HandlerFunc{reply(200, `{"object":"response.compaction","output":[]}`)}

	for range 2 {
		got := w.post("/v1/responses/compact", body)
		if got.status != 200 || !strings.Contains(got.body, "response.compaction") {
			t.Errorf("client got %d %s", got.status, got.body)
		}

		if sent := w.last(); sent.path != "/v1/responses/compact" {
			t.Errorf("asked at %s", sent.path)
		}
	}

	if hits := w.hits(); hits != "a/m b/m a/m b/m" {
		t.Errorf("an upstream that does not compact was cooled: tried %s", hits)
	}
}
