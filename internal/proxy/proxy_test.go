package proxy

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/shallow"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// world is a gyrouter in front of one fake upstream that plays every account: what it
// answers depends on the key and model a request arrives with.
type world struct {
	t     testing.TB
	api   *httptest.Server
	up    *httptest.Server
	file  *config.File
	store *store.Store
	s     *Server

	mu    sync.Mutex
	plays map[string][]http.HandlerFunc // by "<key>/<model>", call after call; the last repeats
	got   []received
}

type received struct {
	who    string // "<key>/<model>"
	path   string
	body   string
	header http.Header
}

func newWorld(t testing.TB, edit func(c *config.Config)) *world {
	w := &world{t: t, plays: map[string][]http.HandlerFunc{}}

	w.up = httptest.NewServer(http.HandlerFunc(w.upstream))
	t.Cleanup(w.up.Close)

	file, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	err = file.Update(func(c *config.Config) error {
		for _, id := range []string{"a", "b"} {
			c.Credentials = append(c.Credentials, config.Credential{
				ID: id, Name: "account " + id, Method: "http", Auth: "key", Key: id,
				APIs:    []string{"chat", "responses", "messages", "completions"},
				BaseURL: w.up.URL + "/v1",
			})
		}

		c.Policies[0].Retries, c.Policies[0].Wait = 0, 0

		c.Models = []config.Model{
			{ID: "one", Targets: []config.Target{
				{Credential: "a", Model: "m"}, {Credential: "b", Model: "m"},
			}},
			{ID: "folder/solo", Targets: []config.Target{{Credential: "a", Model: "solo"}}},
		}

		c.Keys = []config.Key{
			{ID: "k1", Name: "all", Key: "gy-all", Enabled: true},
			{ID: "k2", Name: "narrow", Key: "gy-narrow", Enabled: true, Models: []string{"folder/*"}},
			{ID: "k3", Name: "off", Key: "gy-off", Models: []string{}},
		}

		if edit != nil {
			edit(c)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	w.file = file

	w.store, err = store.Open(t.TempDir(), slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.store.Close() })

	w.s = &Server{Config: file, Router: route.New(), Store: w.store, Log: slog.New(slog.DiscardHandler)}

	mux := http.NewServeMux()
	w.s.Routes(mux, http.NotFoundHandler())

	w.api = httptest.NewServer(mux)
	t.Cleanup(w.api.Close)

	return w
}

// upstream answers as the script for the request's key and model says, and otherwise with
// a plain success in the dialect of the path.
func (w *world) upstream(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)

	model := ""
	media, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media == "multipart/form-data" {
		model = formModel(body, params["boundary"])
	} else if o, err := shallow.Parse(body); err == nil {
		model = o.Text("model")
	}

	bearer := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	key := cmp.Or(bearer, r.Header.Get("x-api-key"))
	who := key + "/" + model

	w.mu.Lock()
	w.got = append(w.got, received{who, r.URL.Path, string(body), r.Header.Clone()})

	play := http.HandlerFunc(nil)
	if queue := w.plays[who]; len(queue) > 0 {
		play = queue[0]

		if len(queue) > 1 {
			w.plays[who] = queue[1:]
		}
	}
	w.mu.Unlock()

	switch {
	case play != nil:
		play(rw, r)
	case bytes.Contains(body, []byte(`"stream":true`)):
		events(chatStream...)(rw, r)
	default:
		reply(200, `{"choices":[{"message":{"content":"from `+key+`"}}],`+
			`"usage":{"prompt_tokens":5,"completion_tokens":2}}`)(rw, r)
	}
}

func reply(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}

		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// events streams the frames one flush at a time, then ends the response.
func events(frames ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)

		for _, frame := range frames {
			io.WriteString(w, frame)
			w.(http.Flusher).Flush()
		}
	}
}

// sse is one event as it goes over the wire.
func sse(event, data string) string {
	if event == "" {
		return "data: " + data + "\n\n"
	}

	return "event: " + event + "\ndata: " + data + "\n\n"
}

var chatStream = []string{
	sse("", `{"choices":[{"index":0,"delta":{"role":"assistant","content":""}}]}`),
	sse("", `{"choices":[{"index":0,"delta":{"content":"Hel"},"finish_reason":null}]}`),
	sse("", `{"choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":null}]}`),
	sse("", `{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`),
	sse("", `{"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2}}`),
	sse("", `[DONE]`),
}

var messagesStream = []string{
	sse("message_start", `{"type":"message_start","message":{"usage":{"input_tokens":9}}}`),
	sse("ping", `{"type":"ping"}`),
	sse("content_block_start", `{"type":"content_block_start","index":0}`),
	sse("content_block_delta", `{"type":"content_block_delta","delta":{"text":"Hi"}}`),
	sse("message_delta", `{"type":"message_delta","usage":{"output_tokens":3}}`),
	sse("message_stop", `{"type":"message_stop"}`),
}

var responsesStream = []string{
	sse("response.created", `{"type":"response.created","response":{}}`),
	sse("response.output_text.delta", `{"type":"response.output_text.delta","delta":"Hi"}`),
	sse("response.completed", `{"type":"response.completed","response":{"usage":{"input_tokens":4}}}`),
}

type answer struct {
	status int
	header http.Header
	body   string
}

// post sends a request to gyrouter as the key that may use everything, unless the headers,
// given as name and value pairs, say otherwise.
func (w *world) post(path, body string, headers ...string) answer {
	w.t.Helper()

	req, _ := http.NewRequest(http.MethodPost, w.api.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer gy-all")

	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	return w.do(req)
}

func (w *world) do(req *http.Request) answer {
	w.t.Helper()

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()

	body, _ := io.ReadAll(res.Body)

	return answer{res.StatusCode, res.Header, string(body)}
}

// hits is who the upstream heard from since the last time this was asked.
func (w *world) hits() string {
	w.mu.Lock()
	defer w.mu.Unlock()

	var who []string
	for _, r := range w.got {
		who = append(who, r.who)
	}

	w.got = nil

	return strings.Join(who, " ")
}

func (w *world) last() received {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.got[len(w.got)-1]
}

const ask = `{"model":"one","messages":[{"role":"user","content":"hi"}]}`

func TestPipeLeavesBytesAlone(t *testing.T) {
	w := newWorld(t, nil)

	// Key order, the spacing inside a value and a field gyrouter has never heard of.
	body := `{ "messages" : [ {"role":"user","content":"hi"} ],  "model":"one", "zeta": 1.50 }`
	upstream := `{"id":"x", "choices":[{"message":{"content":"hello"}}],  "usage":{"prompt_tokens":3}}`
	w.plays["a/m"] = []http.HandlerFunc{reply(200, upstream)}

	got := w.post("/v1/chat/completions", body)

	if got.status != 200 || got.body != upstream {
		t.Errorf("client got %d %q", got.status, got.body)
	}

	// The upstream gets every value as the client wrote it, the model's name apart.
	want := `{"messages":[ {"role":"user","content":"hi"} ],"model":"m","zeta":1.50}`
	if sent := w.last().body; sent != want {
		t.Errorf("upstream got %s\nwant         %s", sent, want)
	}

	for name, want := range map[string]string{
		"X-Gyrouter-Model": "one", "X-Gyrouter-Credential": "account a", "X-Gyrouter-Attempts": "1",
	} {
		if got.header.Get(name) != want {
			t.Errorf("%s: %q, want %q", name, got.header.Get(name), want)
		}
	}
}

func TestPipeStreams(t *testing.T) {
	stream := func(body string) string { return strings.Replace(body, "{", `{"stream":true,`, 1) }

	tests := []struct {
		name    string
		path    string
		body    string
		headers []string
		frames  []string
		want    string            // what the client reads; the frames as sent, if empty
		sent    string            // in the body the upstream received
		header  map[string]string // among the headers it received
	}{
		{
			name: "chat, usage not asked for", path: "/v1/chat/completions", body: stream(ask),
			frames: chatStream,
			want:   strings.Join(append(chatStream[:4:4], chatStream[5]), ""),
			sent:   `"stream_options":{"include_usage":true}`,
			header: map[string]string{"Authorization": "Bearer a"},
		},
		{
			name: "chat, usage asked for", path: "/chat/completions",
			body:   strings.Replace(stream(ask), "{", `{"stream_options":{"include_usage":true,"x":1},`, 1),
			frames: chatStream,
			sent:   `"stream_options":{"include_usage":true,"x":1}`,
		},
		{
			name: "messages", path: "/v1/messages", body: stream(ask), frames: messagesStream,
			headers: []string{"anthropic-beta", "tools-2026"},
			header: map[string]string{
				"X-Api-Key": "a", "Anthropic-Version": "2023-06-01", "Anthropic-Beta": "tools-2026",
				"Authorization": "",
			},
		},
		{
			name: "responses", path: "/v1/v1/responses", body: stream(ask), frames: responsesStream,
			headers: []string{"openai-beta", "responses=v9", "x-stainless-os", "MacOS"},
			header:  map[string]string{"Openai-Beta": "responses=v9", "X-Stainless-Os": ""},
		},
		{
			name: "a last event left open", path: "/v1/chat/completions", body: stream(ask),
			frames: []string{chatStream[1], chatStream[3], "data: [DONE]\n"},
			want:   chatStream[1] + chatStream[3] + sse("", "[DONE]"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, nil)
			w.plays["a/m"] = []http.HandlerFunc{events(tt.frames...)}

			got := w.post(tt.path, tt.body, tt.headers...)

			if want := cmp.Or(tt.want, strings.Join(tt.frames, "")); got.status != 200 || got.body != want {
				t.Errorf("client got %d\n%s\nwant\n%s", got.status, got.body, want)
			}

			up := w.last()
			if !strings.Contains(up.body, tt.sent) {
				t.Errorf("upstream got %s, without %s", up.body, tt.sent)
			}

			for name, want := range tt.header {
				if up.header.Get(name) != want {
					t.Errorf("upstream got %s: %q, want %q", name, up.header.Get(name), want)
				}
			}
		})
	}
}

// TestWalk drives the routing through real HTTP: what the upstream answers on the left,
// what the client sees and who was asked on the right.
func TestWalk(t *testing.T) {
	const overloaded = `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`

	type step struct {
		path   string // /v1/chat/completions when empty
		body   string // ask when empty
		status int
		says   string // in the body the client got
		header [2]string
		hits   string
	}

	tests := []struct {
		name  string
		plays map[string][]http.HandlerFunc
		steps []step
	}{
		{
			name:  "a limit moves on and cools the target",
			plays: map[string][]http.HandlerFunc{"a/m": {reply(429, `{"error":{"message":"slow down"}}`)}},
			steps: []step{
				{status: 200, says: "from b", hits: "a/m b/m", header: [2]string{"X-Gyrouter-Attempts", "2"}},
				{status: 200, says: "from b", hits: "b/m", header: [2]string{"X-Gyrouter-Attempts", "1"}},
			},
		},
		{
			name: "an error inside a stream that has said nothing yet",
			plays: map[string][]http.HandlerFunc{
				"a/m": {events(messagesStream[0], messagesStream[1], sse("error", overloaded))},
				"b/m": {events(messagesStream...)},
			},
			steps: []step{{
				path: "/v1/messages", body: `{"model":"one","stream":true}`,
				status: 200, says: strings.Join(messagesStream, ""), hits: "a/m b/m",
			}},
		},
		{
			name:  "an answer cut short is no answer",
			plays: map[string][]http.HandlerFunc{"a/m": {reply(200, `{"choices":[{"message":`)}},
			steps: []step{{status: 200, says: "from b", hits: "a/m b/m"}},
		},
		{
			name: "an error with a status of 200",
			plays: map[string][]http.HandlerFunc{
				"a/m": {reply(200, `{"error":{"message":"The server is busy"}}`)},
			},
			steps: []step{{status: 200, says: "from b", hits: "a/m b/m"}},
		},
		{
			name: "a stream cut off after it began",
			plays: map[string][]http.HandlerFunc{
				"a/m": {events(chatStream[0], chatStream[1])},
			},
			steps: []step{{
				body: `{"model":"one","stream":true}`, status: 200, hits: "a/m",
				says: chatStream[0] + chatStream[1] + sse("", `{"error":{"message":`+
					`"the upstream's answer stopped short","type":"api_error"}}`),
			}},
		},
		{
			name: "a stream whose connection breaks after it began",
			plays: map[string][]http.HandlerFunc{
				"a/m": {func(w http.ResponseWriter, r *http.Request) {
					events(chatStream[0], chatStream[1])(w, r)
					panic(http.ErrAbortHandler)
				}},
			},
			steps: []step{{
				body: `{"model":"one","stream":true}`, status: 200, hits: "a/m",
				says: chatStream[0] + chatStream[1] + sse("", `{"error":{"message":`+
					`"the upstream's answer stopped short","type":"api_error"}}`),
			}},
		},
		{
			name: "a request larger than is taken",
			steps: []step{{
				body: strings.Repeat(" ", maxBody+1), status: 413,
				says: "the request is larger than the 64 MB gyrouter takes",
			}},
		},
		{
			name: "a failure a stream reports once it began cools the target",
			plays: map[string][]http.HandlerFunc{
				"a/m": {events(responsesStream[0], responsesStream[1], sse("response.failed",
					`{"type":"response.failed","response":{"error":{"message":"boom"}}}`)), nil},
			},
			steps: []step{
				{path: "/v1/responses", body: `{"model":"one","stream":true}`, status: 200,
					says: "boom", hits: "a/m"},
				{path: "/v1/responses", body: `{"model":"one"}`, status: 200, hits: "b/m"},
			},
		},
		{
			name: "a stream that ends before it says anything",
			plays: map[string][]http.HandlerFunc{
				"a/m": {events(chatStream[0])},
			},
			steps: []step{{
				body: `{"model":"one","stream":true}`, status: 200, says: "Hel", hits: "a/m b/m",
			}},
		},
		{
			name: "a bad upstream key benches the account, and the client is not blamed",
			plays: map[string][]http.HandlerFunc{
				"a/m": {reply(401, `{"error":{"message":"bad key"}}`)},
				"b/m": {reply(500, `oops`)},
			},
			steps: []step{
				{status: 502, says: `"message":"the upstream said: oops","type":"api_error"`, hits: "a/m b/m"},
				{body: `{"model":"folder/solo"}`, status: 429, says: "all_targets_cooling", hits: "",
					header: [2]string{"Retry-After", "300"}},
			},
		},
		{
			name: "a refusal cools nothing and is what the client is told",
			plays: map[string][]http.HandlerFunc{
				"a/m": {reply(400, `{"error":{"message":"too long","type":"context_length_exceeded"}}`)},
				"b/m": {reply(503, `busy`)},
			},
			steps: []step{
				{status: 400, says: `"message":"too long","type":"context_length_exceeded"`, hits: "a/m b/m"},
				{status: 400, says: "too long", hits: "a/m"},
			},
		},
		{
			name: "overloaded everywhere, in the words of each dialect",
			plays: map[string][]http.HandlerFunc{
				"a/m": {reply(529, overloaded)},
				"b/m": {reply(503, ``)},
			},
			steps: []step{
				{path: "/v1/messages", status: 529, hits: "a/m b/m", says: `{"type":"error",` +
					`"error":{"message":"the upstream answered 503","type":"overloaded_error"}}`},
			},
		},
		{
			name:  "a server error stays one while it cools down",
			plays: map[string][]http.HandlerFunc{"a/solo": {reply(500, `oops`)}},
			steps: []step{
				{body: `{"model":"folder/solo"}`, status: 502, says: "the upstream said: oops", hits: "a/solo"},
				{body: `{"model":"folder/solo"}`, status: 502, says: "folder/solo cannot answer now: oops",
					hits: "", header: [2]string{"Retry-After", "2"}},
			},
		},
		{
			name:  "an overload stays one while it cools down",
			plays: map[string][]http.HandlerFunc{"a/solo": {reply(529, overloaded)}},
			steps: []step{
				{body: `{"model":"folder/solo"}`, status: 503, says: "overloaded_error", hits: "a/solo"},
				{body: `{"model":"folder/solo"}`, status: 503, says: "folder/solo cannot answer now", hits: ""},
			},
		},
		{
			name: "a retry-after is kept to",
			plays: map[string][]http.HandlerFunc{
				"a/solo": {reply(429, `{"error":{"message":"slow down"}}`, "Retry-After", "40")},
			},
			steps: []step{
				{body: `{"model":"folder/solo"}`, status: 429, says: "slow down", hits: "a/solo",
					header: [2]string{"Retry-After", "40"}},
				{body: `{"model":"folder/solo"}`, status: 429, says: "all_targets_cooling", hits: "",
					header: [2]string{"Retry-After", "40"}},
			},
		},
		{
			name: "what a key may not use does not exist",
			steps: []step{
				{body: `{"model":"nope"}`, status: 404, says: "the model nope does not exist; GET"},
				{body: `{"model":"Solo"}`, status: 404, says: "did you mean folder/solo?"},
				{body: `{"model":"Folder-so.lo"}`, status: 404, says: "did you mean folder/solo?"},
				{body: `{"model":"solo-20260501"}`, status: 404, says: "did you mean folder/solo?"},
				{body: `{"model":"sol(high)"}`, status: 404, says: "did you mean folder/solo?"},
				{path: "/api/v1/chat/completions", body: `{"model":"nope"}`, status: 404, says: "the model nope"},
				{path: "/openai/v1/chat/completions/", body: `{"model":"nope"}`, status: 404, says: "the model nope"},
				{path: "/v1/messages/v1/messages", body: `{"model":"nope"}`, status: 404, says: "the model nope"},
				{path: "/v1", status: 404, says: "it goes into your client"},
				{path: "/nope", status: 404, says: "there is no POST /nope here"},
				{path: "/v1/", status: 404, says: "it goes into your client"},
				{path: "/v1/nope", status: 404, says: "there is no POST /v1/nope here"},
				{body: `{"model":"one","stream":true`, status: 400, says: "has to be a JSON object"},
				{body: `{"messages":[]}`, status: 400, says: "names no model"},
			},
		},
		{
			name: "the endpoints that are only forwarded",
			plays: map[string][]http.HandlerFunc{
				"a/m": {reply(200, `{"data":[{"embedding":[0.1]}],"usage":{"prompt_tokens":8}}`)},
			},
			steps: []step{
				{path: "/v1/embeddings", body: `{"model":"one","input":"x"}`, status: 200,
					says: `"embedding":[0.1]`, hits: "a/m"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t, nil)
			w.plays = tt.plays

			for i, s := range tt.steps {
				got := w.post(cmp.Or(s.path, "/v1/chat/completions"), cmp.Or(s.body, ask))

				if got.status != s.status || !strings.Contains(got.body, s.says) {
					t.Errorf("step %d: client got %d %s\nwant %d with %s",
						i+1, got.status, got.body, s.status, s.says)
				}

				if hits := w.hits(); hits != s.hits {
					t.Errorf("step %d: asked [%s], want [%s]", i+1, hits, s.hits)
				}

				name, want := s.header[0], s.header[1]
				if name != "" && got.header.Get(name) != want {
					t.Errorf("step %d: %s is %q, want %q", i+1, name, got.header.Get(name), want)
				}
			}
		})
	}
}

func TestTakes(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models = append(c.Models,
			config.Model{ID: "blind", Meta: config.Meta{Input: []string{"text"}},
				Targets: []config.Target{{Credential: "a", Model: "m"}}},
			config.Model{ID: "twice", Meta: config.Meta{Input: []string{"text"}},
				Targets: []config.Target{{Credential: "b", Model: "see"}, {Credential: "a", Model: "m"}}},
			config.Model{ID: "eyes", Meta: config.Meta{Input: []string{"text", "image"}},
				Targets: []config.Target{{Credential: "b", Model: "see"}}},
			config.Model{ID: "both", Targets: []config.Target{{Use: "blind"}, {Use: "eyes"}}},
		)
	})

	const picture = `{"model":%q,"messages":[{"role":"user","content":[` +
		`{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`
	const table = `{"model":"blind","messages":[{"role":"user","content":[{"type":"file",` +
		`"file":{"file_data":"data:text/csv;base64,YSxiCg==","filename":"t.csv"}}]}]}`

	tests := []struct {
		body   string
		status int
		hits   string
		says   string
	}{
		{body: `{"model":"both"}`, status: 200, hits: "a/m"},
		{body: fmt.Sprintf(picture, "both"), status: 200, hits: "b/see"},
		{body: fmt.Sprintf(picture, "blind"), status: 400, says: "blind takes no image"},
		{body: table, status: 200, hits: "a/m"},
	}

	for _, tt := range tests {
		got := w.post("/v1/chat/completions", tt.body)

		if got.status != tt.status || !strings.Contains(got.body, tt.says) {
			t.Errorf("%s: client got %d %s, want %d with %s",
				tt.body, got.status, got.body, tt.status, tt.says)
		}

		if hits := w.hits(); hits != tt.hits {
			t.Errorf("%s: asked [%s], want [%s]", tt.body, hits, tt.hits)
		}
	}

	// What sees is only cooling down, and the client hears that it may be back.
	w.plays["b/see"] = []http.HandlerFunc{reply(429, `slow down`, "Retry-After", "20")}
	w.post("/v1/chat/completions", fmt.Sprintf(picture, "both"))

	got := w.post("/v1/chat/completions", fmt.Sprintf(picture, "both"))
	if got.status != 400 || !strings.Contains(got.body, "another upstream of both, which may,") {
		t.Errorf("client got %d %s", got.status, got.body)
	}

	// What it takes is the model's to say: its other account would refuse the picture as well.
	got = w.post("/v1/chat/completions", fmt.Sprintf(picture, "twice"))
	if !strings.Contains(got.body, "twice takes no image") || strings.Contains(got.body, "which may") {
		t.Errorf("client got %d %s", got.status, got.body)
	}

	// A model that takes no files is given a text file as its words, not as a file part.
	w.post("/v1/chat/completions", table)
	sent := w.last().body
	if strings.Contains(sent, "file_data") || !strings.Contains(sent, "a,b") {
		t.Errorf("upstream got %s", sent)
	}

	// The rest of a request in the credential's own dialect stays as it was, tools and all.
	w.post("/v1/responses", `{"model":"blind","tools":[{"type":"web_search"}],"input":[`+
		`{"role":"user","content":[{"type":"input_text","text":"Sum it."},{"type":"input_file",`+
		`"file_data":"data:text/csv;base64,YSxiCg==","filename":"t.csv"}]}]}`)
	sent = w.last().body
	if strings.Contains(sent, "input_file") || !strings.Contains(sent, "a,b") ||
		!strings.Contains(sent, `"web_search"`) {
		t.Errorf("upstream got %s", sent)
	}
}

func TestEffortInName(t *testing.T) {
	w := newWorld(t, nil)

	tests := []struct {
		body   string
		status int
		says   string // in the body the client got
		sent   string // in the body the upstream got
	}{
		{`{"model":"one(high)"}`, 200, "", `"model":"m","reasoning_effort":"high"`},
		{`{"model":"one(high)","reasoning_effort":"low"}`, 200, "", `"reasoning_effort":"low"`},
		{`{"model":"nope(high)"}`, 404, "nope(high)", ""},
	}

	for _, tt := range tests {
		got := w.post("/v1/chat/completions", tt.body)
		if got.status != tt.status || !strings.Contains(got.body, tt.says) {
			t.Errorf("%s: client got %d %s, want %d with %s",
				tt.body, got.status, got.body, tt.status, tt.says)
		}

		if tt.sent != "" && !strings.Contains(w.last().body, tt.sent) {
			t.Errorf("%s: upstream got %s, want %s in it", tt.body, w.last().body, tt.sent)
		}
	}

	if row := w.logged(len(tests))[0]; row.Model != "nope" {
		t.Errorf("a model there is not is logged as %s", row.Model)
	}
}

func TestEffortVariant(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models[0].Targets[0].Model = "m-{effort}"
		c.Models[0].Efforts = map[string]string{"low": "low", "high": "high"}
	})

	tests := []struct{ body, sent string }{
		{`{"model":"one"}`, `"model":"m-low"`}, // medium, and high is the top
		{`{"model":"one","reasoning_effort":"high"}`, `"model":"m-high"`},
		{`{"model":"one(xhigh)"}`, `"model":"m-high"`},
		{`{"model":"one","reasoning_effort":"none"}`, `"model":"m-low"`},
	}

	for _, tt := range tests {
		w.post("/v1/chat/completions", tt.body)

		if got := w.last().body; !strings.Contains(got, tt.sent) {
			t.Errorf("%s: upstream got %s, want %s in it", tt.body, got, tt.sent)
		}
	}

	w.post("/v1/messages", `{"model":"one","max_tokens":9,"output_config":{"effort":"low"},`+
		`"messages":[{"role":"system","content":[],"output_config":{"effort":"high"}},`+
		`{"role":"user","content":"hi"}]}`)

	if got := w.last().body; !strings.Contains(got, `"model":"m-high"`) {
		t.Errorf("a level changed on the way: upstream got %s", got)
	}

	// Gone past while it cools down, it is named as it would have been asked.
	w.plays["a/m-low"] = []http.HandlerFunc{reply(429, `{"error":{"message":"Rate limit reached"}}`)}
	w.post("/v1/chat/completions", ask)
	w.post("/v1/chat/completions", ask)

	if trace := string(w.logged(7)[0].Trace); !strings.Contains(trace, `"upstream":"m-low","skipped":true`) {
		t.Errorf("the trace does not name the variant that was skipped: %s", trace)
	}
}

// The web sends a target with no levels of its own as an empty map: the model's apply.
func TestEmptyTargetEfforts(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models[0].Targets[0].Efforts = map[string]string{}
		c.Models[0].Efforts = map[string]string{"low": "low", "high": "high"}
	})

	w.post("/v1/chat/completions", `{"model":"one","reasoning_effort":"xhigh"}`)

	if got := w.last().body; !strings.Contains(got, `"reasoning_effort":"high"`) {
		t.Errorf("upstream got %s, want the model's top level", got)
	}

	w.post("/v1/messages", `{"model":"one","max_tokens":9,"output_config":{"effort":"max"},`+
		`"messages":[{"role":"user","content":"hi"}]}`)
	w.post("/v1/chat/completions", `{"model":"one","reasoning_effort":"low"}`)

	for i, want := range []string{"", "effort max is not listed here, sent as high",
		"effort xhigh is not listed here, sent as high"} {
		if trace := string(w.logged(3)[i].Trace); !strings.Contains(trace, want) ||
			want == "" && strings.Contains(trace, "effort") {
			t.Errorf("the trace says %s, want %q", trace, want)
		}
	}
}

func TestSimilar(t *testing.T) {
	cfg := &config.Config{}
	for _, id := range []string{
		"zai/glm-5.3", "zai/glm-5.3-flash", "claude-opus-5-6", "claude-sonnet-5-5",
		"claude-sonnet-5-6", "claude-sonnet-5-6-thinking", "o3", "secret/kimi-k3",
	} {
		cfg.Models = append(cfg.Models, config.Model{ID: id, Hidden: id == "o3"})
	}

	key := &config.Key{Models: []string{"!secret/*"}}

	for asked, want := range map[string]string{
		"glm-5.3-flsh":             "zai/glm-5.3-flash zai/glm-5.3",
		"claude-sonet-5-6":         "claude-sonnet-5-6 claude-sonnet-5-5",
		"claude-sonnet-5-6-latest": "claude-sonnet-5-6",
		"sonnet-5-6":               "claude-sonnet-5-6 claude-sonnet-5-6-thinking",
		"claude":                   "claude-opus-5-6 claude-sonnet-5-5 claude-sonnet-5-6",
		"o3-mini":                  "", // it is hidden
		"o4":                       "",
		"kimi-k3":                  "",
		"gpt-5.4":                  "",
	} {
		if got := strings.Join(similar(cfg, key, asked), " "); got != want {
			t.Errorf("%s: got %q, want %q", asked, got, want)
		}
	}
}

func TestKeys(t *testing.T) {
	w := newWorld(t, nil)

	tests := []struct {
		name    string
		headers []string
		model   string
		status  int
		says    string
	}{
		{"bearer", []string{"Authorization", "Bearer gy-all"}, "one", 200, ""},
		{"x-api-key", []string{"Authorization", "", "x-api-key", "gy-all"}, "one", 200, ""},
		{"by itself", []string{"Authorization", "gy-all"}, "one", 200, ""},
		{"in small letters", []string{"Authorization", "bearer gy-all"}, "one", 200, ""},
		{"beside a proxy's own", []string{"Authorization", "Basic eA==", "x-api-key", "gy-all"}, "one", 200, ""},
		{"none", []string{"Authorization", ""}, "one", 401, "no API key was sent"},
		{"unknown", []string{"Authorization", "Bearer gy-wrong"}, "one", 401, "no such API key"},
		{"disabled", []string{"Authorization", "Bearer gy-off"}, "one", 401, "turned off"},
		{"allowed by pattern", []string{"Authorization", "Bearer gy-narrow"}, "folder/solo", 200, ""},
		{"in other capitals", []string{"Authorization", "Bearer gy-narrow"}, "Folder/SOLO", 200, ""},
		{"in capitals, outside it", []string{"Authorization", "Bearer gy-narrow"}, "ONE", 404, "does not exist"},
		{"outside its pattern", []string{"Authorization", "Bearer gy-narrow"}, "one", 404, "does not exist"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := w.post("/v1/chat/completions", `{"model":"`+tt.model+`"}`, tt.headers...)
			if got.status != tt.status || !strings.Contains(got.body, tt.says) {
				t.Errorf("got %d %s, want %d %s", got.status, got.body, tt.status, tt.says)
			}

			if isFinal := got.header.Get("x-should-retry") == "false"; isFinal != (tt.status == 401) {
				t.Errorf("a %d that is not to be asked again: %v", got.status, isFinal)
			}
		})
	}
}

func TestKeyless(t *testing.T) {
	w := newWorld(t, func(c *config.Config) { c.Settings.RequireKey = false })

	if got := w.post("/v1/chat/completions", ask, "Authorization", ""); got.status != 200 {
		t.Errorf("from this machine: %d %s", got.status, got.body)
	}

	// The same request, as a reverse proxy would pass it on from anywhere.
	got := w.post("/v1/chat/completions", ask, "Authorization", "", "X-Forwarded-For", "203.0.113.9")
	if got.status != 401 {
		t.Errorf("through a proxy: %d %s", got.status, got.body)
	}
}

func TestModels(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Models[1].Created = 1797536000
		c.Models[1].Efforts = map[string]string{"low": "low", "max": "max", "default": "low"}
		c.Models[1].Meta = config.Meta{
			Name: "Solo", Kind: "chat", Context: 200000, MaxOutput: 8192, Input: []string{"text", "image"},
			Reasoning: true, Tools: true, Price: config.Price{Input: 0.15, CacheRead: 0.03},
			Extra: map[string]jsontext.Value{"capabilities": jsontext.Value(`{"batch":{"supported":true}}`)},
		}

		c.Models = append(c.Models, config.Model{
			ID: "folder/hidden", Hidden: true, Targets: []config.Target{{Credential: "a", Model: "h"}},
		})
	})

	get := func(path, key string) answer {
		req, _ := http.NewRequest(http.MethodGet, w.api.URL+path, nil)
		req.Header.Set("x-api-key", key)

		return w.do(req)
	}

	all := get("/v1/models", "gy-all")
	for _, want := range []string{
		`"object":"list"`, `"id":"one"`, `"first_id":"one"`, `"last_id":"folder/solo"`,
	} {
		if !strings.Contains(all.body, want) {
			t.Errorf("the list lacks %s: %s", want, all.body)
		}
	}

	if strings.Contains(all.body, "folder/hidden") {
		t.Errorf("a hidden model is listed: %s", all.body)
	}

	if narrow := get("/models", "gy-narrow"); strings.Contains(narrow.body, `"id":"one"`) {
		t.Errorf("a key sees a model it may not use: %s", narrow.body)
	}

	if got := get("/v1/models/one", "gy-narrow"); got.status != 404 {
		t.Errorf("a model the key may not use: %d", got.status)
	}

	// "one" is not to be hinted at either.
	if got := get("/v1/models/on", "gy-narrow"); strings.Contains(got.body, "one") {
		t.Errorf("a key was told of a model it may not use: %s", got.body)
	}

	solo := get("/v1/models/folder/solo", "gy-narrow")
	for _, want := range []string{
		`"id":"folder/solo"`, `"object":"model"`, `"type":"model"`, `"owned_by":"folder"`,
		`"created":1797536000`, `"created_at":"2026-12-17T19:33:20Z"`,
		`"name":"Solo"`, `"display_name":"Solo"`, `"kind":"chat"`,
		`"context_length":200000`, `"max_input_tokens":200000`, `"max_tokens":8192`,
		`"context_window":200000`, `"max_model_len":200000`,
		`"top_provider":{"context_length":200000,"max_completion_tokens":8192}`,
		`"input_modalities":["text","image"]`,
		`"image_input":{"supported":true}`, `"thinking":{"supported":true}`,
		`"effort":{"low":{"supported":true},"max":{"supported":true},"supported":true}`,
		`"batch":{"supported":true}`,
		`"thinking_levels":["low","max"]`,
		`"supported_parameters":["max_tokens","temperature","top_p","stop","tools","tool_choice",` +
			`"reasoning"]`,
		`"prompt":"0.00000015"`, `"input_cache_read":"0.00000003"`,
	} {
		if !strings.Contains(solo.body, want) {
			t.Errorf("the entry lacks %s:\n%s", want, solo.body)
		}
	}
}

func TestForms(t *testing.T) {
	w := newWorld(t, nil)
	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "audio/mpeg")
		rw.Write([]byte{0xff, 0xfb, 0x00, '\n', '\n'})
	}}

	var form bytes.Buffer

	mw := multipart.NewWriter(&form)
	mw.WriteField("model", "one")
	mw.WriteField("language", "en")
	file, _ := mw.CreateFormFile("file", "speech.wav")
	file.Write([]byte("RIFF\r\n--not a boundary\r\n\x00\x01"))
	mw.Close()

	got := w.post("/v1/audio/transcriptions", form.String(), "Content-Type", mw.FormDataContentType())

	media := got.header.Get("Content-Type")
	if got.status != 200 || got.body != "\xff\xfb\x00\n\n" || media != "audio/mpeg" {
		t.Errorf("client got %d %q %s", got.status, got.body, media)
	}

	want := strings.Replace(form.String(), "\r\n\r\none\r\n", "\r\n\r\nm\r\n", 1)
	if sent := w.last().body; sent != want {
		t.Errorf("upstream got\n%q\nwant\n%q", sent, want)
	}
}

func TestExtra(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Credentials[0].Extra = map[string]jsontext.Value{
			"chat":     jsontext.Value(`{"thinking":{"clear":false},"seed":null,"service_tier":"flex"}`),
			"messages": jsontext.Value(`{"never":"here"}`),
		}
		c.Models[0].Targets[0].Extra = map[string]jsontext.Value{
			"chat": jsontext.Value(`{"service_tier":"priority"}`),
		}
	})

	w.post("/v1/chat/completions",
		`{"model":"one","seed":7,"thinking":{"type":"enabled"},"messages":[]}`)

	want := `{"model":"m","thinking":{"type":"enabled","clear":false},"messages":[],` +
		`"service_tier":"priority"}`
	if sent := w.last().body; sent != want {
		t.Errorf("upstream got %s\nwant         %s", sent, want)
	}
}

func TestHeaders(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Credentials[0].Headers = "api-key: {key}\nAuthorization: Token {key}\n\nX-Team:  blue \n" +
			"X-Model: {model}\nContent-Type:"
	})

	w.post("/v1/chat/completions", ask, "X-Team", "red", "User-Agent", "client/1")

	got := w.last().header
	for name, want := range map[string]string{
		"Api-Key": "a", "Authorization": "Token a", "X-Team": "blue", "User-Agent": "Go-http-client/1.1",
		"X-Model": "m",
	} {
		if got.Get(name) != want {
			t.Errorf("upstream got %s: %q, want %q", name, got.Get(name), want)
		}
	}

	if kind, ok := got["Content-Type"]; ok {
		t.Errorf("upstream got Content-Type: %q, want none", kind)
	}
}

// A credential that signed in sends its token, and asks for a new one when the upstream
// will not have it.
func TestSignedIn(t *testing.T) {
	tests := []struct {
		name   string
		renews string // what the authorization server says to a renewal
		hits   string
		holds  string
	}{
		{
			"a token withdrawn early is renewed", `{"access_token":"fresh"}`,
			"stale/m fresh/m", "fresh",
		},
		{
			"a sign-in that is over moves on", `{"error":"invalid_grant"}`,
			"stale/m b/m", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			office := httptest.NewServer(reply(200, tt.renews))
			t.Cleanup(office.Close)

			w := newWorld(t, func(c *config.Config) {
				c.Credentials[0].Auth = "oauth"
				c.Credentials[0].OAuth = &config.OAuth{
					DeviceURL: office.URL, TokenURL: office.URL, ClientID: "gy",
					Access: "stale", Refresh: "r0",
				}
			})
			w.s.Tokens = &upstream.Tokens{Config: w.file}
			w.plays["stale/m"] = []http.HandlerFunc{reply(401, `{"error":{"message":"expired"}}`)}

			if a := w.post("/v1/chat/completions", ask); a.status != 200 {
				t.Errorf("answered %d %s", a.status, a.body)
			}

			if hits := w.hits(); hits != tt.hits {
				t.Errorf("the upstream heard from %s, want %s", hits, tt.hits)
			}

			if holds := w.file.Snapshot().Credential("a").OAuth.Access; holds != tt.holds {
				t.Errorf("holds the token %q, want %q", holds, tt.holds)
			}
		})
	}
}

func TestSilence(t *testing.T) {
	impatient := func(c *config.Config) {
		c.Policies[0].FirstByte = config.Duration(50 * time.Millisecond)
		c.Policies[0].Idle = config.Duration(50 * time.Millisecond)
		c.Policies[0].Retries = 1
	}

	hang := func(rw http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

	for _, body := range []string{ask, `{"model":"one","stream":true}`} {
		w := newWorld(t, impatient)
		w.plays["a/m"] = []http.HandlerFunc{hang}

		if got := w.post("/v1/chat/completions", body); got.status != 200 || w.hits() != "a/m b/m" {
			t.Errorf("%s: client got %d %s", body, got.status, got.body)
		}
	}

	// A stream that opens and then stops talking, with the client already reading.
	w := newWorld(t, impatient)
	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		events(chatStream[0], chatStream[1])(rw, r)
		<-r.Context().Done()
	}}

	got := w.post("/v1/chat/completions", `{"model":"one","stream":true}`)
	if !strings.HasSuffix(got.body, sse("", `{"error":{"message":"the upstream went silent",`+
		`"type":"api_error"}}`)) {
		t.Errorf("client got %s", got.body)
	}

	if hits := w.hits(); hits != "a/m" {
		t.Errorf("asked [%s]", hits)
	}

	// Codex hears of it by an event of its own.
	w = newWorld(t, impatient)
	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		events(chatStream[0], chatStream[1])(rw, r)
		<-r.Context().Done()
	}}

	got = w.post("/v1/responses", `{"model":"one","stream":true,"input":"hi"}`)
	if !strings.Contains(got.body, "event: response.failed") ||
		!strings.Contains(got.body, `"code":"server_error","message":"the upstream went silent"`) {
		t.Errorf("Codex got %s", got.body)
	}
}

func TestUnreachable(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		c.Credentials[0].BaseURL = "http://127.0.0.1:1/v1"
		c.Policies[0].Retries = 1
	})

	began := time.Now()

	got := w.post("/v1/chat/completions", ask)
	if attempts := got.header.Get("X-Gyrouter-Attempts"); got.status != 200 || attempts != "3" {
		t.Errorf("client got %d %s after %s attempts", got.status, got.body, attempts)
	}

	if row := w.logged(1)[0]; row.Attempts != 2 {
		t.Errorf("two targets were asked, the log says %d", row.Attempts)
	}

	if time.Since(began) < 250*time.Millisecond {
		t.Error("the retry did not wait")
	}
}

// What comes with a status of 200 and is no answer, in the client's dialect or another, and what
// is one under another name.
func TestFalseAnswer(t *testing.T) {
	const (
		page   = "\n<!doctype html><title>Sign in</title>"
		answer = `{"choices":[{"message":{"content":"hi"},"finish_reason":"stop"}]}`
		stream = `data: {"choices":[{"delta":{"content":"hi"},"finish_reason":"stop"}]}` + "\n\n"
	)

	for _, tt := range []struct{ media, sent, said string }{
		{"text/html; charset=utf-8", page, "a web page came in place of an answer: Sign in"},
		{"application/json", `{"code":401,"msg":"token expired","success":false}`, `"class":"auth"`},
		{"application/json", `{}`, `"class":"server"`},
		{"text/plain", "service is starting", `"class":"server"`},
		{"text/html", answer, ""},
		{"text/plain", stream, ""},
	} {
		site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", tt.media)
			io.WriteString(w, tt.sent)
		}))
		defer site.Close()

		for _, path := range []string{"/v1/chat/completions", "/v1/messages"} {
			w := newWorld(t, func(c *config.Config) {
				c.Credentials[0].BaseURL = site.URL
				c.Policies[0].Retries = 0
			})

			attempts := "1"
			if tt.said != "" {
				attempts = "2"
			}

			body := ask
			if tt.sent == stream {
				body = streamed(ask)
			}

			got := w.post(path, body)
			if got.status != 200 || got.header.Get("X-Gyrouter-Attempts") != attempts {
				t.Errorf("%s, %s: client got %d %s", path, tt.sent, got.status, got.body)
			}

			if trace := string(w.logged(1)[0].Trace); !strings.Contains(trace, tt.said) {
				t.Errorf("%s, %s: the log says %s", path, tt.sent, trace)
			}
		}
	}
}

func TestClientLeaves(t *testing.T) {
	w := newWorld(t, nil)

	arrived, cancelled := make(chan struct{}), make(chan struct{})

	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		close(arrived)
		<-r.Context().Done()
		close(cancelled)
	}}

	ctx, cancel := context.WithCancel(t.Context())

	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, w.api.URL+"/v1/chat/completions",
		strings.NewReader(ask))
	req.Header.Set("Authorization", "Bearer gy-all")

	go http.DefaultClient.Do(req)

	<-arrived
	cancel()

	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the upstream request outlived its client")
	}

	time.Sleep(50 * time.Millisecond)

	if hits := w.hits(); hits != "a/m" {
		t.Errorf("after the client left, asked [%s]", hits)
	}

	if step := w.logged(1)[0].Trace; !strings.Contains(string(step), `"class":"cancelled"`) {
		t.Errorf("the trace blames the upstream: %s", step)
	}

	// Nobody was benched for it.
	w.plays["a/m"] = nil
	if got := w.post("/v1/chat/completions", ask); !strings.Contains(got.body, "from a") {
		t.Errorf("the next client got %s", got.body)
	}
}

func TestStreamFailsOnce(t *testing.T) {
	w := newWorld(t, nil)

	failure := sse("error", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	w.plays["a/m"] = []http.HandlerFunc{events(messagesStream[0], messagesStream[3], failure)}

	if got := w.post("/v1/messages", `{"model":"one","stream":true}`); !strings.HasSuffix(got.body, failure) {
		t.Errorf("the client is told more than the upstream said: %s", got.body)
	}
}

// A recording that breaks off is not to be taken for a whole one.
func TestSpeechBreaksOff(t *testing.T) {
	w := newWorld(t, nil)
	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "audio/mpeg")
		rw.Write([]byte("half of it"))
		rw.(http.Flusher).Flush()

		panic(http.ErrAbortHandler)
	}}

	body := strings.NewReader(`{"model":"one","input":"hi"}`)
	req, _ := http.NewRequest("POST", w.api.URL+"/v1/audio/speech", body)
	req.Header.Set("Authorization", "Bearer gy-all")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()

	if got, err := io.ReadAll(res.Body); err == nil {
		t.Errorf("%d and %q read as a whole answer", res.StatusCode, got)
	}
}

func TestStop(t *testing.T) {
	w := newWorld(t, nil)

	moved := make(chan Running, 4)
	w.s.Moved = func(r Running) { moved <- r }

	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}}

	answered := make(chan answer)
	go func() { answered <- w.post("/v1/chat/completions", ask) }()

	began, asks := <-moved, <-moved
	if began.Model != "one" || began.Key != "k1" || began.Credential != "" {
		t.Errorf("began %+v", began)
	}

	if asks.ID != began.ID || asks.Credential != "a" || asks.Upstream != "m" {
		t.Errorf("asks %+v", asks)
	}

	w.s.Stop(began.ID)

	got := <-answered
	if got.status != 499 || !strings.Contains(got.body, "stopped by gyrouter") {
		t.Errorf("the client got %d %s", got.status, got.body)
	}

	if over := <-moved; over.ID != began.ID || !over.IsOver || len(w.s.Running()) != 0 {
		t.Errorf("still running %+v", over)
	}
}

func TestClose(t *testing.T) {
	w := newWorld(t, nil)

	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		w.s.Close()
		<-r.Context().Done()
	}}

	got := w.post("/v1/chat/completions", ask)
	if got.status != 503 || !strings.Contains(got.body, "stopped by gyrouter") {
		t.Errorf("the client got %d %s", got.status, got.body)
	}
}

func TestStopMidway(t *testing.T) {
	w := newWorld(t, nil)

	w.plays["a/m"] = []http.HandlerFunc{func(rw http.ResponseWriter, r *http.Request) {
		events(chatStream[0], chatStream[1])(rw, r)
		http.NewResponseController(rw).Flush()
		w.s.Stop(w.s.Running()[0].ID)
		<-r.Context().Done()
	}}

	got := w.post("/v1/chat/completions", `{"model":"one","stream":true}`)
	if !strings.Contains(got.body, "stopped by gyrouter") {
		t.Errorf("the client got %d %s", got.status, got.body)
	}
}

func TestSession(t *testing.T) {
	turn := func(history string) string {
		return fmt.Sprintf(`{"system":"be brief","messages":[{"role":"user","content":%s]}`, history)
	}

	first := turn(`[{"type":"text","text":"hello","cache_control":{"type":"ephemeral"}}]}`)
	later := turn(`[{"type":"text","text":"hello"}]},{"role":"assistant","content":"hi"},` +
		`{"role":"user","content":"and now?"}`)
	other := turn(`"something else"}`)

	of := func(body string, headers ...string) string {
		o, err := shallow.Parse([]byte(body))
		if err != nil {
			t.Fatal(err)
		}

		c := &call{fields: o, r: httptest.NewRequest(http.MethodPost, "/", nil)}
		for i := 0; i+1 < len(headers); i += 2 {
			c.r.Header.Set(headers[i], headers[i+1])
		}

		return c.conversation()
	}

	if of(first) != of(later) || of(first) == of(other) {
		t.Errorf("sessions: %q, %q, %q", of(first), of(later), of(other))
	}

	tests := []struct {
		body    string
		headers []string
		want    string
	}{
		{`{"prompt_cache_key":"pck","user":"u"}`, nil, "pck"},
		{`{"metadata":{"user_id":"claude-session"},"user":"u"}`, nil, "claude-session"},
		{`{"user":"u"}`, []string{"x-session-id", "h"}, "h"},
		{`{"user":"u","input":"plain"}`, nil, `u"plain"`},
		{`{"input":"plain"}`, []string{"x-session-id", "h"}, "h"},
		{`{"instructions":"be brief","input":"plain"}`, nil, `"be brief""plain"`},
	}

	for _, tt := range tests {
		if got := of(tt.body, tt.headers...); got != tt.want {
			t.Errorf("%s: session %q, want %q", tt.body, got, tt.want)
		}
	}
}

func TestClient(t *testing.T) {
	for _, c := range []struct {
		name, from, forwarded, want string
	}{
		{"straight from the internet", "203.0.113.7:5000", "", "203.0.113.7"},
		{"the internet forges a hop", "203.0.113.7:5000", "198.51.100.1", "203.0.113.7"},
		{"behind Traefik on Docker", "10.0.1.5:4000", "198.51.100.9", "198.51.100.9"},
		{"behind two proxies", "127.0.0.1:4000", "198.51.100.9, 10.0.1.5", "198.51.100.9"},
		{"a forged hop before the real client", "10.0.1.5:4000", "1.2.3.4, 198.51.100.9",
			"198.51.100.9"},
		{"on this machine", "[::1]:4000", "", "::1"},
		{"a tailnet peer", "100.83.134.9:4000", "198.51.100.9", "100.83.134.9"},
		{"a proxy that forwards garbage", "10.0.1.5:4000", "unknown", "10.0.1.5"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/v1/models", nil)
			r.RemoteAddr = c.from

			if c.forwarded != "" {
				r.Header.Set("X-Forwarded-For", c.forwarded)
			}

			if got := Client(r); got != c.want {
				t.Errorf("Client = %s, want %s", got, c.want)
			}
		})
	}
}

// A proxy that adds a header of its own leaves the client's first, and that may be empty.
func TestLocal(t *testing.T) {
	r := httptest.NewRequest("GET", "/v1/models", nil)
	r.RemoteAddr = "127.0.0.1:4000"

	if !Local(r) {
		t.Error("a request from this machine is not local")
	}

	r.Header["X-Forwarded-For"] = []string{"", "203.0.113.7"}

	if Local(r) {
		t.Error("one a proxy passed on is")
	}
}

func TestContinuation(t *testing.T) {
	w := newWorld(t, nil)
	refuse := reply(400, `{"error":{"message":"not today"}}`)

	tests := []struct {
		name, body string
		made       http.HandlerFunc // what b answers the first request with
	}{
		{"whole", `{"model":"one","input":"hi"}`,
			reply(200, `{"id":"resp_whole","object":"response","output":[],"usage":{"input_tokens":4}}`)},
		{"streamed", `{"model":"one","input":"hi","stream":true}`, events(
			sse("response.created", `{"type":"response.created","response":{"id":"resp_streamed"}}`),
			sse("response.output_text.delta", `{"type":"response.output_text.delta","delta":"Hi"}`),
			sse("response.completed", `{"type":"response.completed","response":{"id":"resp_streamed"}}`),
		)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w.plays["a/m"] = []http.HandlerFunc{refuse, nil}
			w.plays["b/m"] = []http.HandlerFunc{tt.made, nil}

			if got := w.post("/v1/responses", tt.body); got.status != 200 || w.hits() != "a/m b/m" {
				t.Fatalf("first: %d %s", got.status, got.body)
			}

			// a answers now, but only b keeps the response this one continues.
			next := `{"model":"one","input":"and then?","previous_response_id":"resp_` + tt.name + `"}`
			if got := w.post("/v1/responses", next); got.status != 200 || w.hits() != "b/m" {
				t.Errorf("continued: %d %s", got.status, got.body)
			}
		})
	}

	// Another model may take the conversation over, on the account that keeps it.
	err := w.file.Update(func(c *config.Config) error {
		c.Models = append(c.Models, config.Model{ID: "stronger", Targets: []config.Target{
			{Credential: "a", Model: "big"}, {Credential: "b", Model: "big"},
		}})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	next := `{"model":"stronger","input":"think","previous_response_id":"resp_whole"}`
	if got := w.post("/v1/responses", next); got.status != 200 || w.hits() != "b/big" {
		t.Errorf("continued by another model: %d %s", got.status, got.body)
	}

	// A response gyrouter never saw made goes wherever the policy sends it.
	w.post("/v1/responses", `{"model":"one","input":"x","previous_response_id":"resp_elsewhere"}`)
	if got := w.hits(); got != "a/m" {
		t.Errorf("unknown: tried %s", got)
	}
}

// A client whose thread has expired starts another once it reads the code.
func TestExpiredThread(t *testing.T) {
	w := newWorld(t, nil)
	expired := `{"type":"error","error":{"message":"No thread","type":"not_found_error",` +
		`"details":{"error_code":"thread_not_found"}}}`
	w.plays["a/m"] = []http.HandlerFunc{reply(404, expired), nil}
	w.plays["b/m"] = []http.HandlerFunc{reply(404, expired)}

	got := w.post("/v1/messages", `{"model":"one","max_tokens":9,"messages":[{"role":"user",`+
		`"content":"and then?"}],"thread":{"type":"continue","previous_message_id":"msg_1"}}`)
	if got.status != 404 || strings.TrimSpace(got.body) != expired {
		t.Errorf("continued: %d %s", got.status, got.body)
	}

	w.hits()
	w.post("/v1/messages",
		`{"model":"one","max_tokens":9,"messages":[{"role":"user","content":"hi"}]}`)

	if got := w.hits(); got != "a/m" {
		t.Errorf("anew: tried %s", got)
	}
}

func TestKindUnsaid(t *testing.T) {
	w := newWorld(t, func(c *config.Config) {
		add := func(id string, to config.Target) {
			c.Models = append(c.Models, config.Model{ID: id, Targets: []config.Target{to}})
		}

		add("vectors", config.Target{Credential: "a", Model: "embed-3"})
		add("combo", config.Target{Use: "vectors"})
		c.Models = append(c.Models, config.Model{
			ID: "both", Targets: []config.Target{{Use: "big"}},
			Meta: config.Meta{Input: []string{}, Output: []string{}}, // as the form sends them
		})
		c.Models = append(c.Models, config.Model{
			ID: "big", Targets: []config.Target{{Credential: "a", Model: "m"}},
			Meta: config.Meta{Name: "Big", Context: 1000}, Efforts: map[string]string{"low": "low"},
		})
		add("ears", config.Target{Credential: "a", Model: "whisper-1"})
	})
	cfg := w.file.Snapshot()

	probe := func(id string) *route.Failure {
		m := cfg.Model(id)
		return w.s.Probe(t.Context(), route.Leaf{
			Model: m, Target: &m.Targets[0],
			Credential: cfg.Credential("a"), Policy: cfg.Policy(""),
		})
	}

	if entry := string(describe(cfg, cfg.Model("both"))); strings.Contains(entry, "Big") ||
		!strings.Contains(entry, `"context_length":1000`) ||
		!strings.Contains(entry, `"thinking_levels":["low"]`) {
		t.Errorf("a combo is not described as its first member: %s", entry)
	}

	entry := string(describe(cfg, cfg.Model("combo")))
	if !strings.Contains(entry, `"kind":"embedding"`) {
		t.Errorf("a combo of embedding models is listed as %s", entry)
	}

	w.s.Try(t.Context(), cfg.Model("combo"))
	probe("vectors")

	if f := probe("ears"); f == nil || f.Class != route.Request {
		t.Errorf("a transcription model is probed: %+v", f)
	}

	if len(w.got) != 2 || w.got[0].path != "/v1/embeddings" || w.got[1].path != "/v1/embeddings" {
		t.Errorf("the upstream was asked %+v", w.got)
	}
}
