package admin

import (
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/bcrypt"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/proxy"
	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/store"
	"github.com/gyohng/gyrouter/internal/tailnet"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// desk is an instance with its admin signed in, and one upstream that answers "hello" to
// the model "good" and a rate limit to any other.
type desk struct {
	t      *testing.T
	s      *Server
	url    string
	client *http.Client
	up     *httptest.Server
}

func newDesk(t *testing.T) *desk {
	t.Setenv("GYROUTER_PASSWORD", "open sesame")

	d := &desk{t: t}
	quiet := slog.New(slog.DiscardHandler)

	d.up = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/v1/models":
			io.WriteString(w, `{"data":[{"id":"good","display_name":"Good","max_input_tokens":1000,`+
				`"max_tokens":100,"capabilities":{"effort":{"supported":true,"low":{"supported":true},`+
				`"high":{"supported":true},"max":{"supported":false}}}},{"id":"bad"}]}`)
		case r.URL.Path == "/device":
			io.WriteString(w, `{"device_code":"dev-1","user_code":"WDJB-MJHT","interval":0.01,`+
				`"expires_in":60,"verification_uri":"https://example.com/device"}`)
		case r.URL.Path == "/token":
			io.WriteString(w, `{"access_token":"a1","refresh_token":"r1","expires_in":3600}`)
		case r.URL.Path == "/api/monitor/usage/quota/limit":
			io.WriteString(w, `{"success":true,"data":{"level":"pro","limits":[{"type":"TOKENS_LIMIT",`+
				`"unit":3,"number":5,"percentage":12,"nextResetTime":1798000000000}]}}`)
		case strings.Contains(string(body), `"model":"good"`):
			w.Header().Set("x-ratelimit-limit-requests", "100")
			w.Header().Set("x-ratelimit-remaining-requests", "99")
			io.WriteString(w, `{"choices":[{"message":{"content":"hello"}}],`+
				`"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":{"message":"Rate limit reached"}}`)
		}
	}))
	t.Cleanup(d.up.Close)

	dir := t.TempDir()

	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	if err := Setup(cfg, quiet); err != nil {
		t.Fatal(err)
	}

	err = cfg.Update(func(c *config.Config) error {
		c.Policies[0].Wait = 0 // what is refused is refused at once
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	events := new(Events)
	cfg.Saved = events.Config

	kept, err := store.Open(t.TempDir(), quiet, events.Requests)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { kept.Close() })

	router := route.New()
	router.Changed = func() {
		events.State("cooling", func() any {
			cooling, _ := router.State()
			return cooling
		})
	}

	local := &upstream.Local{Dir: dir, Sandbox: "none", OptOut: func() bool { return false }}
	t.Cleanup(local.Stop)

	limits := &quota.Reader{Local: local}

	tokens := &upstream.Tokens{Config: cfg, Log: quiet, Ended: events.SignIn}

	api := &proxy.Server{
		Config: cfg, Router: router, Store: kept, Log: quiet, Local: local, Tokens: tokens,
		Seen: limits.Seen, Moved: events.Running,
	}
	d.s = &Server{
		Config: cfg, Router: router, Store: kept, Proxy: api, Events: events, Quota: limits,
		Tokens: tokens, Log: quiet, Version: "test", Dir: dir, Catalog: new(upstream.Catalog),
		Tailnet: &tailnet.Node{
			Dir: filepath.Join(dir, "tailscale"), Changed: func(tailnet.Status) {}, Log: quiet,
		},
	}

	mux := http.NewServeMux()
	d.s.Routes(mux)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	jar, _ := cookiejar.New(nil)
	d.url, d.client = srv.URL, &http.Client{Jar: jar}

	if status, said := d.call("POST", "/api/login", `{"password":"open sesame"}`, nil); status != 200 {
		t.Fatalf("signing in: %d %s", status, said)
	}

	return d
}

// call makes one call, decodes a good answer into into, and returns the status with the
// error an answer that is not good carries.
func (d *desk) call(method, path, body string, into any) (int, string) {
	d.t.Helper()

	req, _ := http.NewRequest(method, d.url+path, strings.NewReader(body))

	res, err := d.client.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer res.Body.Close()

	data, _ := io.ReadAll(res.Body)

	var problem struct {
		Error string `json:"error"`
	}

	if res.StatusCode != http.StatusOK {
		json.Unmarshal(data, &problem)
		return res.StatusCode, problem.Error
	}

	if into != nil {
		if err := json.Unmarshal(data, into); err != nil {
			d.t.Fatalf("%s %s answered %s: %v", method, path, data, err)
		}
	}

	return res.StatusCode, ""
}

// ok makes a call that has to go well.
func (d *desk) ok(method, path, body string, into any) {
	d.t.Helper()

	if status, said := d.call(method, path, body, into); status != http.StatusOK {
		d.t.Fatalf("%s %s: %d %s", method, path, status, said)
	}
}

// told is one message of the socket.
type told struct {
	Event string         `json:"event"`
	Data  jsontext.Value `json:"data"`
}

// listen opens the socket as a page that knows the log up to a row. What it returns waits for
// the next message.
func (d *desk) listen(after int64) func() told {
	d.t.Helper()

	at := fmt.Sprintf("%s/api/live?after=%d", d.url, after)

	conn, _, err := websocket.Dial(d.t.Context(), at, &websocket.DialOptions{HTTPClient: d.client})
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(func() { conn.CloseNow() })

	conn.SetReadLimit(1 << 20)

	return func() (m told) {
		d.t.Helper()

		ctx, cancel := context.WithTimeout(d.t.Context(), 3*time.Second)
		defer cancel()

		_, data, err := conn.Read(ctx)
		if err != nil {
			d.t.Fatal(err)
		}

		json.Unmarshal(data, &m)

		return m
	}
}

// account makes a credential on the test upstream and returns its id.
func (d *desk) account(name string) string {
	d.t.Helper()

	var cr config.Credential

	d.ok("POST", "/api/credentials", fmt.Sprintf(
		`{"name":%q,"method":"http","apis":["chat"],"auth":"key","key":"k","baseURL":%q}`,
		name, d.up.URL+"/v1"), &cr)

	return cr.ID
}

func TestSession(t *testing.T) {
	d := newDesk(t)

	stranger := &http.Client{}

	for _, path := range []string{"/api/config", "/api/state", "/api/live", "/api/export"} {
		res, err := stranger.Get(d.url + path)
		if err != nil || res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a session: %v, %v", path, res.StatusCode, err)
		}
	}

	began := time.Now()

	for range 2 {
		res, _ := stranger.Post(d.url+"/api/login", "application/json", strings.NewReader(`{"password":"guess"}`))
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("a wrong password: %d", res.StatusCode)
		}
	}

	if time.Since(began) < 500*time.Millisecond {
		t.Error("a second wrong password was answered as fast as the first")
	}

	// A new password signs every other session out, and keeps this one.
	other, _ := cookiejar.New(nil)
	elsewhere := &http.Client{Jar: other}
	elsewhere.Post(d.url+"/api/login", "application/json", strings.NewReader(`{"password":"open sesame"}`))

	at := d.url + "/api/live"

	conn, _, err := websocket.Dial(t.Context(), at, &websocket.DialOptions{HTTPClient: elsewhere})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	conn.Read(t.Context()) // its hello

	var cfg config.Config
	d.ok("GET", "/api/config", "", &cfg)

	if cfg.Settings.Password != "" || cfg.Settings.Secret != "" {
		t.Error("the config was sent with its secrets")
	}

	d.ok("PUT", "/api/settings", `{"password":"new words","requireKey":true,"log":{"days":7}}`, nil)
	d.ok("GET", "/api/config", "", &cfg)

	if res, _ := elsewhere.Get(d.url + "/api/config"); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("the other session after the password changed: %d", res.StatusCode)
	}

	d.s.Events.Config()

	if _, said, err := conn.Read(t.Context()); err == nil {
		t.Errorf("the other session was still told %s", said)
	}

	if cfg.Settings.Log.Days != 7 || !cfg.Settings.RequireKey {
		t.Errorf("settings were saved as %+v", cfg.Settings)
	}

	copied := httptest.NewRequest("GET", "/api/config", nil)
	good := sign(d.s.Config.Snapshot().Settings.Secret, time.Now().Unix()+60)
	copied.AddCookie(&http.Cookie{Name: cookie, Value: good})

	if !d.s.signedIn(copied) {
		t.Fatal("the cookie is no good to begin with")
	}

	d.ok("POST", "/api/logout", "", nil)

	if status, _ := d.call("GET", "/api/config", "", nil); status != http.StatusUnauthorized {
		t.Errorf("after signing out: %d", status)
	}

	if d.s.signedIn(copied) {
		t.Error("a copy of the cookie is still good after signing out")
	}
}

// A page on another port of the same host comes with the cookie, and is refused all the same.
func TestOtherSites(t *testing.T) {
	mux := http.NewServeMux()
	newDesk(t).s.Routes(mux)

	for site, want := range map[string]int{
		"same-origin": http.StatusUnauthorized, "same-site": http.StatusForbidden,
		"cross-site": http.StatusForbidden,
	} {
		r := httptest.NewRequest("POST", "/api/keys", strings.NewReader("{}"))
		r.Header.Set("Sec-Fetch-Site", site)

		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)

		if w.Code != want {
			t.Errorf("%s: %d, want %d", site, w.Code, want)
		}
	}
}

func TestPrivate(t *testing.T) {
	d := newDesk(t)

	const private = `{"privateAdmin":true}`
	elsewhere := func(method, path, body string) int {
		req, _ := http.NewRequest(method, d.url+path, strings.NewReader(body))
		req.Header.Set("X-Forwarded-For", "203.0.113.7")

		res, err := d.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()

		return res.StatusCode
	}

	// Whoever would be locked out by it cannot turn it on.
	if status := elsewhere("PUT", "/api/settings", private); status != http.StatusBadRequest {
		t.Errorf("turned on from elsewhere: %d", status)
	}

	var other config.Config
	d.ok("GET", "/api/export", "", &other)
	other.Settings.PrivateAdmin = true
	backup, _ := json.Marshal(other)

	if status := elsewhere("POST", "/api/import", string(backup)); status != http.StatusOK {
		t.Errorf("imported from elsewhere: %d", status)
	}
	if status := elsewhere("GET", "/api/config", ""); status != http.StatusOK {
		t.Errorf("shut out by an import: %d", status)
	}

	d.ok("PUT", "/api/settings", private, nil)
	if status := elsewhere("GET", "/api/config", ""); status != http.StatusNotFound {
		t.Errorf("from elsewhere: %d", status)
	}

	d.ok("GET", "/api/config", "", nil)
}

func TestDeletes(t *testing.T) {
	d := newDesk(t)
	a, b := d.account("first"), d.account("second")

	of := func(id string) string { return fmt.Sprintf(`{"credential":%q,"model":"good"}`, id) }

	d.ok("POST", "/api/models", `[
		{"id":"only","targets":[`+of(a)+`]},
		{"id":"both","targets":[`+of(a)+`,`+of(b)+`]},
		{"id":"combo","targets":[{"use":"only"}]},
		{"id":"combo-2","targets":[{"use":"combo"},{"use":"both"}]}]`, nil)
	d.ok("POST", "/api/trackers", fmt.Sprintf(`{"name":"plan","credential":%q,"kind":"zai"}`, a), nil)

	join := `[
		{"id":"only","targets":[` + of(b) + `]},
		{"id":"new","targets":[` + of(a) + `]}]`

	var added undoable
	d.ok("POST", "/api/models?join", join, &added)
	d.ok("POST", "/api/undo/"+added.Undo, "", nil)

	if m := d.s.Config.Snapshot().Models; len(m) != 4 || len(m[0].Targets) != 1 {
		t.Fatalf("no longer joined, the models are %+v", m)
	}

	d.ok("POST", "/api/models?join", join, nil)

	if m := d.s.Config.Snapshot().Models; len(m) != 5 || len(m[0].Targets) != 2 || m[0].Targets[1].Credential != b {
		t.Fatalf("joined, the models are %+v", m)
	}

	// Another account for a model comes right after the first, not after what it falls back to.
	other := fmt.Sprintf(`{"credential":%q,"model":"bad"}`, a)
	d.ok("PUT", "/api/models/only", `{"id":"only","targets":[`+of(a)+`,`+other+`]}`, nil)
	d.ok("POST", "/api/models?join", `[{"id":"only","targets":[`+of(b)+`]}]`, nil)

	if m := d.s.Config.Snapshot().Models[0]; len(m.Targets) != 3 || m.Targets[1].Credential != b {
		t.Fatalf("with a fallback, the joined targets are %+v", m.Targets)
	}

	d.ok("PUT", "/api/models/only", `{"id":"only","targets":[`+of(a)+`]}`, nil)

	p := d.s.Config.Snapshot().Policies[0]
	p.Name = "mine"

	body, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}

	d.ok("POST", "/api/policies", string(body), &p)
	d.ok("POST", "/api/assign", fmt.Sprintf(`{"models":["both"],"policy":%q}`, p.ID), nil)

	d.s.Router.Restore([]route.Cooling{{Key: a}, {Key: a + "/good"}, {Key: b}}, nil)

	d.ok("DELETE", "/api/policies/"+p.ID, "", nil)
	d.ok("DELETE", "/api/credentials/"+a, "", nil)

	if cooling, _ := d.s.Router.State(); len(cooling) != 1 || cooling[0].Key != b {
		t.Errorf("cooling after the deletion: %+v", cooling)
	}

	var cfg config.Config
	d.ok("GET", "/api/config", "", &cfg)

	left := map[string]int{}
	for _, m := range cfg.Models {
		if m.Policy == p.ID {
			t.Errorf("%s is on a policy that is gone", m.ID)
		}

		left[m.ID] = len(m.Targets)
	}

	if !maps.Equal(left, map[string]int{"both": 1, "combo-2": 1}) || len(cfg.Trackers) != 0 {
		t.Errorf("left are %v and trackers %v", left, cfg.Trackers)
	}
}

// A cooldown goes with the last model that has its target, and not before.
func TestCooldownOfDroppedTarget(t *testing.T) {
	d := newDesk(t)
	a := d.account("first")

	target := fmt.Sprintf(`"targets":[{"credential":%q,"model":"good"}]`, a)
	d.ok("POST", "/api/models", `[{"id":"one",`+target+`},{"id":"two",`+target+`}]`, nil)
	d.s.Router.Restore([]route.Cooling{{Key: a + "/good"}, {Key: a + "/tried"}}, nil)

	for _, step := range []struct {
		model string
		left  int
	}{{"one", 1}, {"two", 0}} {
		d.ok("DELETE", "/api/models", fmt.Sprintf("[%q]", step.model), nil)

		if cooling, _ := d.s.Router.State(); len(cooling) != step.left {
			t.Errorf("without %s, cooling is %+v", step.model, cooling)
		}
	}
}

// What an upstream taught overrules the settings, until one of them is set anew.
func TestLessonOfChangedSetting(t *testing.T) {
	const target = `{"credential":%q,"model":"org/good"%s}`

	tests := []struct {
		name, model, target string
		url                 string
		isKept              bool
	}{
		{name: "another name", model: `,"meta":{"name":"One"}`, isKept: true},
		{name: "efforts", model: `,"efforts":{"xhigh":"xhigh"}`},
		{name: "output cap", model: `,"meta":{"maxOutput":64000}`},
		{name: "quirks of the target", target: `,"compat":{"thinking":"effort"}`},
		{name: "efforts of the target", target: `,"efforts":{"xhigh":"xhigh"}`},
		{name: "address", url: "http://127.0.0.1:9/v2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDesk(t)
			a := d.account("first")
			model := func(more, own string) string {
				return fmt.Sprintf(`{"id":"one","targets":[`+target+`]%s}`, a, own, more)
			}

			lesson := a + "/org/good/chat"
			if err := d.s.Store.Learn(lesson, quirk.Learned{Levels: []string{"high"}}); err != nil {
				t.Fatal(err)
			}
			d.s.Proxy = &proxy.Server{Store: d.s.Store, Log: d.s.Log} // reads it from there

			d.ok("POST", "/api/models", "["+model("", "")+"]", nil)

			if tt.url != "" {
				cr := *d.s.Config.Snapshot().Credential(a)
				cr.BaseURL = tt.url
				body, _ := json.Marshal(cr)
				d.ok("PUT", "/api/credentials/"+a, string(body), nil)
			} else {
				d.ok("PUT", "/api/models/one", model(tt.model, tt.target), nil)
			}

			if _, isKept := d.s.Proxy.Learned()[lesson]; isKept != tt.isKept {
				t.Errorf("kept is %v", isKept)
			}
		})
	}
}

func TestEntities(t *testing.T) {
	d := newDesk(t)
	a := d.account("first")

	var (
		key config.Key
		cfg config.Config
	)

	d.ok("POST", "/api/keys", `{"name":"laptop","enabled":true,"models":["glm/flash"]}`, &key)

	if !strings.HasPrefix(key.Key, "gy-") || key.ID == "" {
		t.Errorf("a new key was given %+v", key)
	}

	target := fmt.Sprintf(`"targets":[{"credential":%q,"model":"good"}]`, a)

	d.ok("POST", "/api/models", `[{"id":"glm/flash",`+target+`}]`, nil)
	d.ok("POST", "/api/models", `[{"id":"fast","targets":[{"use":"glm/flash"}]}]`, nil)

	for _, tt := range []struct {
		method, path, body string
		status             int
		says               string
	}{
		{"POST", "/api/models", `[{"id":"glm/flash",` + target + `}]`, 400, `"glm/flash" already`},
		{"POST", "/api/models", `[{"id":"half",` + target + `},{"id":"fast",` + target + `}]`, 400,
			`"fast" already`},
		{"DELETE", "/api/models", `["half"]`, 404, "not here any more"},
		{"POST", "/api/models", `[{"id":"bad id",` + target + `}]`, 400, "a model id is a path"},
		{"POST", "/api/models", `[{"id":"glm//flash",` + target + `}]`, 400, "one slash between names"},
		{"POST", "/api/models", `[{"id":"none","targets":[]}]`, 400, "needs at least one target"},
		{"DELETE", "/api/policies/default", ``, 400, "can be edited, not deleted"},
		{"PUT", "/api/credentials/nobody", `{"name":"x"}`, 404, "not here any more"},
		{"PUT", "/api/credentials/" + a, `{"name":"x","method":"http"}`, 400, "needs at least one API"},
		{"POST", "/api/keys", `{"name":"twin","key":"` + key.Key + `"}`, 400, "same value"},
		{"POST", "/api/credentials", `{"name":`, 400, ""},
	} {
		status, said := d.call(tt.method, tt.path, tt.body, nil)
		if status != tt.status || !strings.Contains(said, tt.says) {
			t.Errorf("%s %s: %d %q, want %d %q", tt.method, tt.path, status, said, tt.status, tt.says)
		}
	}

	// A model under a new name takes along whatever named it.
	created := d.s.Config.Snapshot().Models[0].Created
	d.ok("PUT", "/api/models/glm/flash", `{"id":"glm/flash-2","policy":"default",`+target+`}`, nil)
	d.ok("GET", "/api/config", "", &cfg)

	renamed, fast := cfg.Models[0], cfg.Models[1]
	if renamed.ID != "glm/flash-2" || renamed.Created != created || created == 0 ||
		fast.Targets[0].Use != "glm/flash-2" || cfg.Keys[0].Models[0] != "glm/flash-2" {
		t.Errorf("after the rename: %+v, %+v, key %v", renamed, fast, cfg.Keys[0].Models)
	}

	// A key saved without its value is given a new one.
	d.ok("PUT", "/api/keys/"+key.ID, `{"name":"laptop","enabled":true}`, nil)
	d.ok("GET", "/api/config", "", &cfg)

	if again := cfg.Keys[0].Key; !strings.HasPrefix(again, "gy-") || again == key.Key {
		t.Errorf("regenerated, the key is %q", again)
	}

	d.ok("DELETE", "/api/models", `["glm/flash-2"]`, nil) // and fast, which uses nothing else
	d.ok("DELETE", "/api/keys/"+key.ID, "", nil)
	d.ok("DELETE", "/api/credentials/"+a, "", nil)
	d.ok("GET", "/api/config", "", &cfg)

	if len(cfg.Models)+len(cfg.Keys)+len(cfg.Credentials) != 0 {
		t.Errorf("left over: %+v", cfg)
	}

	if cfg.Gone[key.ID] != key.Name || cfg.Gone[a] == "" {
		t.Errorf("the log has no names for what was deleted: %v", cfg.Gone)
	}
}

func TestRetarget(t *testing.T) {
	d := newDesk(t)
	a, b := d.account("first"), d.account("second")

	models := func() string {
		said := []string{}
		for _, m := range d.s.Config.Snapshot().Models {
			for _, t := range m.Targets {
				said = append(said, fmt.Sprintf("%s:%s/%s", m.ID, strings.NewReplacer(a, "a", b, "b").Replace(t.Credential), t.Model))
			}
		}

		return strings.Join(said, " ")
	}

	of := func(credential, name string) string {
		return fmt.Sprintf(`{"credential":%q,"model":%q}`, credential, name)
	}

	d.ok("POST", "/api/models", fmt.Sprintf(`[{"id":"one","targets":[%s]},{"id":"two","targets":[%s,%s]},
		{"id":"both","targets":[%s,%s]}]`,
		of(a, "old"), of(b, "old"), of(a, "old"), of(a, "old"), of(a, "new")), nil)

	was := models()

	var done undoable
	d.ok("POST", "/api/retarget", fmt.Sprintf(`{"credentials":[%q],"from":"old","to":"new"}`, a), &done)

	if got := models(); got != "one:a/new two:b/old two:a/new both:a/old both:a/new" {
		t.Errorf("retargeted: %s", got)
	}

	d.ok("POST", "/api/undo/"+done.Undo, "", nil)

	if got := models(); got != was {
		t.Errorf("undone: %s", got)
	}

	d.ok("POST", "/api/models", fmt.Sprintf(`[{"id":"three","meta":{"name":"Old","context":100,"price":{"input":1}},"targets":[%s]},
		{"id":"four","meta":{"context":100,"price":{"input":7}},"targets":[%s]}]`, of(a, "old"), of(a, "old")), nil)

	d.ok("POST", "/api/retarget", fmt.Sprintf(`{"credentials":[%q],"from":"old","to":"new",
		"was":{"meta":{"name":"Old","context":100,"price":{"input":1}}},"now":{"meta":{"name":"New","context":200,"tools":true,"input":["image"],"price":{"input":2}}}}`, a), nil)

	if m := d.s.Config.Snapshot(); m.Model("three").Meta.Name != "New" || m.Model("four").Meta.Name != "" {
		t.Error("a name follows where it was the same, and only there")
	}

	for id, want := range map[string]float64{"three": 2, "four": 7} {
		m := d.s.Config.Snapshot().Model(id)
		if m.Meta.Context != 200 || m.Meta.Price.Input != want || !m.Meta.Tools || len(m.Meta.Input) != 1 {
			t.Errorf("%s followed to %+v", id, m.Meta)
		}
	}

	d.ok("POST", "/api/models", `[{"id":"smart","targets":[{"use":"three"},{"use":"one"}]},
		{"id":"cheap","targets":[{"use":"three"},{"use":"four"}]},{"id":"five","targets":[{"use":"three"}]}]`, nil)

	for _, to := range []string{"four", "five"} {
		d.ok("POST", "/api/retarget", fmt.Sprintf(`{"credentials":[""],"from":"three","to":%q}`, to), nil)
	}

	for id, want := range map[string]string{"smart": "four one", "cheap": "five four", "five": "four"} {
		uses := []string{}
		for _, t := range d.s.Config.Snapshot().Model(id).Targets {
			uses = append(uses, t.Use)
		}

		if got := strings.Join(uses, " "); got != want {
			t.Errorf("%s uses %s, not %s", id, got, want)
		}
	}
}

func TestFolders(t *testing.T) {
	d := newDesk(t)
	target := fmt.Sprintf(`"targets":[{"credential":%q,"model":"good"}]`, d.account("first"))

	for _, id := range []string{"old/one", "old/deep/two", "older/three", "taken/four"} {
		d.ok("POST", "/api/models", fmt.Sprintf(`[{"id":%q,%s}]`, id, target), nil)
	}
	d.ok("POST", "/api/models", `[{"id":"fast","targets":[{"use":"old/deep/two"}]}]`, nil)
	d.ok("POST", "/api/keys", `{"name":"k","enabled":true,"models":["old/*","!old/deep/*","old/one"]}`, nil)

	for _, tt := range []struct {
		method, path, body string
		status             int
		says               string
	}{
		{"PUT", "/api/folders/old", `{"to":"taken"}`, 400, `key "k" would gain or lose taken/four`},
		{"PUT", "/api/folders/older", `{"to":"old"}`, 400, `key "k" would gain or lose old/three`},
		{"PUT", "/api/folders/old/deep", `{"to":"shallow"}`, 200, ""},
		{"PUT", "/api/folders/shallow", `{"to":"old/deep"}`, 200, ""},
		{"PUT", "/api/folders/old", `{"to":"."}`, 400, "a model id is a path"},
		{"PUT", "/api/folders/old", `{"to":"../up"}`, 400, "a model id is a path"},
		{"POST", "/api/assign", `{"models":["fast","nobody"]}`, 404, "not here any more"},
		{"POST", "/api/assign", `{"models":["fast"],"policy":"none"}`, 400, "policy"},
		{"POST", "/api/assign", `{"models":["fast"],"policy":"default"}`, 200, ""},
		{"POST", "/api/assign", `{"models":["fast"],"hidden":true}`, 200, ""},
		{"PUT", "/api/folders/old", `{"to":""}`, 400, "a model id is a path"},
		{"PUT", "/api/folders/old", `{"to":"a//b"}`, 400, "a model id is a path"},
		{"PUT", "/api/folders/ol", `{"to":"new"}`, 404, "not here any more"},
		{"POST", "/api/move", `{"models":["older/three"],"to":"old"}`, 400, `key "k" would gain or lose old/three`},
		{"POST", "/api/move", `{"models":["older/three"],"to":"a//b"}`, 400, "a model id is a path"},
		{"POST", "/api/move", `{"models":["older/three","nobody"],"to":""}`, 404, "not here any more"},
		{"DELETE", "/api/models", `["older/three","nobody"]`, 404, "not here any more"},
	} {
		status, said := d.call(tt.method, tt.path, tt.body, nil)
		if status != tt.status || !strings.Contains(said, tt.says) {
			t.Errorf("%s %s %s: %d %q", tt.method, tt.path, tt.body, status, said)
		}
	}

	if m := d.s.Config.Snapshot().Model("fast"); !m.Hidden || m.Policy != "default" {
		t.Errorf("hidden, fast is on %q: %+v", m.Policy, m)
	}

	// into itself, and out again
	d.ok("PUT", "/api/folders/old", `{"to":"old/deep"}`, nil)
	d.ok("PUT", "/api/folders/old/deep", `{"to":"new"}`, nil)

	ids := func() (ids []string) {
		for _, m := range d.s.Config.Snapshot().Models {
			ids = append(ids, m.ID)
		}
		return ids
	}

	c := d.s.Config.Snapshot()
	if got := fmt.Sprint(ids()); got != "[new/one new/deep/two older/three taken/four fast]" {
		t.Errorf("filed as %s", got)
	}

	names := append(c.Keys[0].Models, c.Models[4].Targets[0].Use)
	if got := fmt.Sprint(names); got != "[new/* !new/deep/* new/one new/deep/two]" {
		t.Errorf("what names them says %s", got)
	}

	d.ok("DELETE", "/api/models", `["new/one","new/deep/two"]`, nil) // and fast, which uses nothing else
	d.ok("POST", "/api/move", `{"models":["older/three"],"to":""}`, nil)
	d.ok("POST", "/api/move", `{"models":["three","taken/four"],"to":"both"}`, nil)

	if got := fmt.Sprint(ids()); got != "[both/three both/four]" {
		t.Errorf("left are %s", got)
	}
}

func TestExportImport(t *testing.T) {
	d := newDesk(t)
	d.account("first")

	req, _ := http.NewRequest("GET", d.url+"/api/export", nil)
	res, _ := d.client.Do(req)
	backup, _ := io.ReadAll(res.Body)

	if !strings.Contains(string(backup), `"password": "$2`) || !strings.Contains(string(backup), `"name": "first"`) {
		t.Fatalf("the export is %s", backup)
	}

	// Brought back over a changed instance, a backup restores all but the password and Tailscale.
	d.ok("PUT", "/api/settings", `{"password":"another"}`, nil)
	second := d.account("second")

	_ = d.s.Config.Update(func(c *config.Config) error {
		c.Settings.Tailscale.Hostname = "here"
		return nil
	})

	var gone undoable
	d.ok("POST", "/api/import", string(backup), &gone)

	var cfg config.Config
	d.ok("GET", "/api/config", "", &cfg)

	if len(cfg.Credentials) != 1 || cfg.Credentials[0].Name != "first" {
		t.Errorf("after the import: %+v", cfg.Credentials)
	}

	if host := cfg.Settings.Tailscale.Hostname; host != "here" {
		t.Errorf("the import renamed the node on the tailnet to %q", host)
	}

	if cfg.Gone[second] != "second" {
		t.Errorf("the log has no name for what the import replaced: %v", cfg.Gone)
	}

	d.ok("POST", "/api/undo/"+gone.Undo, "", nil)

	if n := len(d.s.Config.Snapshot().Credentials); n != 2 {
		t.Errorf("%d credentials after undoing the import, want both", n)
	}

	_ = d.s.Config.Update(func(c *config.Config) error {
		c.Settings.RequireKey, c.Settings.Log.Days = true, 70
		return nil
	})

	had := d.s.Config.Snapshot()
	d.ok("POST", "/api/import", `{"models":[]}`, nil)

	got := d.s.Config.Snapshot()
	if got.Settings != had.Settings || len(got.Policies) != len(had.Policies) {
		t.Errorf("a bare config left %+v, %d policies", got.Settings, len(got.Policies))
	}

	if status, said := d.call("POST", "/api/import", `{"models":[{"id":"x"}]}`, nil); status != 400 {
		t.Errorf("a config that does not hold together: %d %s", status, said)
	}
}

func TestLive(t *testing.T) {
	d := newDesk(t)
	a := d.account("first")

	target := func(model string) string {
		return fmt.Sprintf(`{"credential":%q,"model":%q}`, a, model)
	}

	d.ok("POST", "/api/models", `[{"id":"works","targets":[`+target("good")+`]}]`, nil)
	d.ok("POST", "/api/models", `[{"id":"limited","targets":[`+target("bad")+`]}]`, nil)
	d.ok("POST", "/api/models", `[{"id":"voice","meta":{"kind":"speech"},"targets":[`+target("bad")+`]}]`, nil)
	d.ok("POST", "/api/models", `[{"id":"unsaid","meta":{"context":448},"efforts":{"max":"max"},`+
		`"targets":[`+target("whisper-1")+`]}]`, nil)
	d.ok("POST", "/api/models", `[{"id":"through","targets":[{"use":"unsaid"}]}]`, nil)
	d.ok("POST", "/api/models", `[{"id":"ruled","meta":{"kind":"chat"},"targets":[{"use":"unsaid"}]}]`, nil)

	var known struct {
		Kinds  map[string]string `json:"kinds"`
		Combos map[string]struct {
			Context int               `json:"context"`
			Efforts map[string]string `json:"efforts"`
		} `json:"combos"`
	}

	d.ok("GET", "/api/config", "", &known)

	if len(known.Kinds) != 4 || known.Kinds["through"] != "transcription" || known.Kinds["ruled"] != "chat" {
		t.Errorf("the kinds told: %v", known.Kinds)
	}

	for _, id := range []string{"through", "ruled"} {
		if c := known.Combos[id]; c.Context != 448 || c.Efforts["max"] != "max" {
			t.Errorf("the combo %s is not told as its member: %+v", id, c)
		}
	}

	// What happens is told as it happens.
	next := d.listen(0)

	var (
		trial proxy.Trial
		state struct {
			Version string          `json:"version"`
			Cooling []route.Cooling `json:"cooling"`
		}
		listed []upstream.Listed
	)

	d.ok("POST", "/api/test", `{"model":"works"}`, &trial)

	if trial.Status != 200 || !strings.Contains(trial.Answer, "hello") || len(trial.Trace) != 1 {
		t.Errorf("the test of a model that works: %+v", trial)
	}

	d.ok("POST", "/api/test", `{"model":"limited"}`, &trial)

	if trial.Status != 429 || trial.Trace[0].Class != route.RateLimit {
		t.Errorf("the test of a model that is limited: %+v", trial)
	}

	d.ok("POST", "/api/test", fmt.Sprintf(`{"credential":%q,"upstream":"good"}`, a), &trial)

	if trial.Status != 200 || trial.Trace[0].Upstream != "good" {
		t.Errorf("the test of a credential: %+v", trial)
	}

	for _, model := range []string{"nothing", "voice", "unsaid", "through"} {
		status, _ := d.call("POST", "/api/test", fmt.Sprintf(`{"model":%q}`, model), nil)
		if status != 400 {
			t.Errorf("the test of %s: %d", model, status)
		}
	}

	speech := fmt.Sprintf(`{"credential":%q,"upstream":"tts-1"}`, a)
	if status, _ := d.call("POST", "/api/test", speech, nil); status != 400 {
		t.Errorf("the test of an upstream's speech model: %d", status)
	}

	d.ok("GET", "/api/state", "", &state)

	if state.Version != "test" || len(state.Cooling) != 1 || state.Cooling[0].Key != a+"/bad" ||
		state.Cooling[0].Class != route.RateLimit || state.Cooling[0].Message != "Rate limit reached" {
		t.Errorf("state: %+v", state)
	}

	d.ok("POST", "/api/reset", fmt.Sprintf(`{"cooldown":%q}`, a), nil)
	d.ok("GET", "/api/state", "", &state)

	if len(state.Cooling) != 0 {
		t.Errorf("after the reset: %+v", state.Cooling)
	}

	d.ok("GET", "/api/credentials/"+a+"/models", "", &listed)

	if len(listed) != 2 || listed[1].Name != "Good" || listed[1].Context != 1000 ||
		strings.Join(listed[1].Efforts, " ") != "low high" {
		t.Errorf("the upstream's models: %+v", listed)
	}

	// Three requests that each began, asked one target and ended, a cooldown begun and one over.
	var logged []store.Request

	moves, cooled := 0, 0

	for len(logged) < 3 || moves < 9 || cooled < 2 {
		switch m := next(); m.Event {
		case "requests":
			var rows []store.Request
			json.Unmarshal(m.Data, &rows)
			logged = append(logged, rows...)
		case "running":
			moves++
		case "state":
			cooled++
		}
	}

	// A page that was away is told of what it missed, unless that is not to be had.
	var greeted hello

	json.Unmarshal(d.listen(logged[0].ID)().Data, &greeted)

	if len(greeted.Missed) != 2 || greeted.Missed[0].ID != logged[2].ID || greeted.IsStale ||
		greeted.State.Logged != logged[2].ID || greeted.State.Version != "test" {
		t.Errorf("after an absence: %+v", greeted)
	}

	json.Unmarshal(d.listen(logged[2].ID+1)().Data, &greeted)

	if !greeted.IsStale || len(greeted.Missed) != 0 {
		t.Errorf("after a log begun anew: %+v", greeted)
	}

	var (
		rows []store.Request
		sums []store.Sum
		kept map[string]string
	)

	d.ok("GET", "/api/requests?error=rate_limit", "", &rows)

	if len(rows) != 1 || rows[0].Model != "limited" || rows[0].Key != "admin" {
		t.Errorf("the log: %+v", rows)
	}

	id := rows[0].ID
	d.ok("GET", fmt.Sprintf("/api/requests?id=%d", id), "", &rows)

	if len(rows) != 1 || rows[0].ID != id {
		t.Errorf("one request of the log: %+v", rows)
	}

	d.ok("GET", fmt.Sprintf("/api/requests/%d", rows[0].ID), "", &kept)

	if !strings.Contains(kept["received"], "Rate limit reached") || !strings.Contains(kept["sent"], `"model":"bad"`) {
		t.Errorf("its bodies: %v", kept)
	}

	d.ok("GET", "/api/analytics?by=model&bucket=24h", "", &sums)

	if len(sums) != 3 || sums[0].Group[0] != "good" || sums[1].Group[0] != "limited" ||
		sums[1].Errors != 1 || sums[2].Input != 5 {
		t.Errorf("the sums: %+v", sums)
	}

	if status, said := d.call("GET", "/api/analytics?by=trace", "", nil); status != 400 {
		t.Errorf("sums by something that is no column: %d %s", status, said)
	}

	var instance struct {
		Go     string `json:"go"`
		Config int    `json:"config"`
		Rows   int    `json:"rows"`
	}

	d.ok("GET", "/api/instance", "", &instance)

	if !strings.HasPrefix(instance.Go, "go") || instance.Config == 0 || instance.Rows != 3 {
		t.Errorf("the instance: %+v", instance)
	}
}

func TestReplyCut(t *testing.T) {
	w := httptest.NewRecorder()
	reply(w, http.StatusOK, map[string]string{"request": "你好"[:4]})

	if got := w.Body.String(); got != `{"request":"你�"}` {
		t.Errorf("a body cut inside a character: %s", got)
	}
}

func TestZipped(t *testing.T) {
	h := zipped(func(w http.ResponseWriter, _ *http.Request) { reply(w, http.StatusTeapot, "tea") })

	for _, accepts := range []string{"", "gzip, br"} {
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", accepts)
		h(w, r)

		var body io.Reader = w.Body
		if w.Header().Get("Content-Encoding") == "gzip" {
			body, _ = gzip.NewReader(w.Body)
		} else if accepts != "" {
			t.Error("not compressed")
		}

		got, err := io.ReadAll(body)
		if err != nil || w.Code != http.StatusTeapot || string(got) != `"tea"` {
			t.Errorf("accepting %q: %d %q, %v", accepts, w.Code, got, err)
		}
	}
}

func TestAlone(t *testing.T) {
	cfg := &config.Config{Models: []config.Model{{
		ID: "vectors", Efforts: map[string]string{"low": "low"},
		Meta: config.Meta{Kind: "embedding"},
		Targets: []config.Target{
			{Credential: "a", Model: "other"}, {Credential: "a", Model: "embed", Parked: true},
		},
	}}}

	m := alone(cfg, "a", "embed")
	if m.Meta.Kind != "embedding" || m.Efforts["low"] != "low" {
		t.Errorf("a model set up here is tried bare: %+v", m)
	}

	if len(m.Targets) != 1 || m.Targets[0].Model != "embed" || m.Targets[0].Parked {
		t.Errorf("the target tried is not the one asked for: %+v", m.Targets)
	}

	if m := alone(cfg, "b", "embed"); m.Efforts != nil || m.Targets[0].Credential != "b" {
		t.Errorf("another credential's model is taken for it: %+v", m)
	}
}

func TestQuota(t *testing.T) {
	d := newDesk(t)
	a := d.account("first")

	var (
		plan, passing config.Tracker
		asked, read   quota.Reading
	)

	tracker := `{"name":%q,"credential":%q,"kind":%q}`

	d.ok("POST", "/api/trackers", fmt.Sprintf(tracker, "Plan", a, "zai"), &plan)
	d.ok("POST", "/api/trackers", fmt.Sprintf(tracker, "Limits", a, "headers"), &passing)
	d.ok("GET", "/api/quota/"+plan.ID, "", &asked)

	if asked.Plan != "pro" || len(asked.Quotas) != 1 || asked.Quotas[0].Name != "5 hours" ||
		asked.Quotas[0].Amount != 12 || asked.Quotas[0].ResetAt != 1798000000000 {
		t.Errorf("what the upstream was asked: %+v", asked)
	}

	d.ok("GET", "/api/quota/"+passing.ID, "", &read)

	if read.Error == "" {
		t.Errorf("limits before any answer: %+v", read)
	}

	d.ok("POST", "/api/test", fmt.Sprintf(`{"credential":%q,"upstream":"good"}`, a), nil)

	read = quota.Reading{}
	d.ok("POST", "/api/quota/"+passing.ID, "", &read)

	want := quota.Quota{Name: "Requests", Amount: 1, Limit: 100, Unit: "requests"}
	if len(read.Quotas) != 1 || read.Quotas[0] != want {
		t.Errorf("limits an answer carried: %+v", read)
	}

	if status, _ := d.call("POST", "/api/quota/nothing", "", nil); status != 404 {
		t.Errorf("reading a tracker that is not there: %d", status)
	}

	d.ok("PUT", "/api/trackers", fmt.Sprintf(`[%q, %q]`, passing.ID, plan.ID), nil)

	var cfg config.Config
	d.ok("GET", "/api/config", "", &cfg)

	if got := cfg.Trackers; got[0].ID != passing.ID || got[1].ID != plan.ID {
		t.Errorf("reordered: %+v", got)
	}

	twice := fmt.Sprintf(`[%q, %q]`, plan.ID, plan.ID)
	if status, _ := d.call("PUT", "/api/trackers", twice, nil); status != 400 {
		t.Errorf("an order with one tracker twice: %d", status)
	}
}

// TestProcesses is a credential that is a CLI, seen from the pages: the models it lists,
// a trial of it, the sandbox it runs in and a tracker that is a command.
func TestProcesses(t *testing.T) {
	d := newDesk(t)

	fake, err := filepath.Abs("../upstream/testdata/replay")
	if err != nil {
		t.Fatal(err)
	}

	cli := func(driver, replay string) string {
		var cr config.Credential

		d.ok("POST", "/api/credentials", fmt.Sprintf(
			`{"name":%q,"method":"cli","driver":%[1]q,"command":%q,"env":"REPLAY=%s","sandbox":"none"}`,
			driver, fake, replay), &cr)

		return cr.ID
	}

	var (
		listed  []upstream.Listed
		trial   proxy.Trial
		tracker config.Tracker
		read    quota.Reading
		state   struct {
			Sandbox string `json:"sandbox"`
		}
	)

	d.ok("GET", "/api/credentials/"+cli("agy", "agy-models.txt")+"/models", "", &listed)

	if len(listed) != 1 || listed[0].ID != "gemini-helium-{effort}" ||
		listed[0].Name != "Gemini Helium" || len(listed[0].Efforts) != 2 {
		t.Errorf("the models a CLI lists: %+v", listed)
	}

	codex := cli("codex", "codex.jsonl")

	if status, said := d.call("GET", "/api/credentials/"+codex+"/models", "", nil); status != 502 {
		t.Errorf("the models of a CLI that lists none: %d %s", status, said)
	}

	d.ok("POST", "/api/test", fmt.Sprintf(`{"credential":%q,"upstream":"m"}`, codex), &trial)

	if trial.Status != 200 || !strings.Contains(trial.Answer, "Hello there") {
		t.Errorf("the test of a CLI: %+v", trial)
	}

	d.ok("GET", "/api/state", "", &state)

	if state.Sandbox != "none" {
		t.Errorf("the sandbox: %q", state.Sandbox)
	}

	d.ok("POST", "/api/trackers", fmt.Sprintf(
		`{"name":"Seats","credential":%q,"kind":"script","command":"echo '{\"plan\":\"Team\"}'"}`,
		codex), &tracker)
	d.ok("POST", "/api/quota/"+tracker.ID, "", &read)

	if read.Plan != "Team" {
		t.Errorf("what a tracker's command said: %+v", read)
	}

	// Its terminal is a shell in its own home.
	t.Setenv("SHELL", "/bin/sh")

	url := "ws" + strings.TrimPrefix(d.url, "http") + "/api/credentials/" + codex + "/terminal"

	conn, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{HTTPClient: d.client})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()

	conn.Write(t.Context(), websocket.MessageText, []byte(`{"cols":120,"rows":30}`))
	conn.Write(t.Context(), websocket.MessageBinary, []byte("echo at $HOME, $(stty size)\n"))

	want := "at " + filepath.Join(d.s.Dir, "cli", codex) + ", 30 120"

	for shown := ""; !strings.Contains(shown, want); {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		_, data, err := conn.Read(ctx)
		cancel()

		if err != nil {
			t.Fatalf("the terminal showed %q, want it to show %q: %v", shown, want, err)
		}

		shown += string(data)
	}

	// A new password ends it, also for one who only watches.
	const later = "sleep 1; echo still $((40+2)); sleep 9\n"
	conn.Write(t.Context(), websocket.MessageBinary, []byte(later))
	d.ok("PUT", "/api/settings", `{"password":"new words"}`, nil)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			break
		}

		if strings.Contains(string(data), "still 42") {
			t.Fatal("the terminal went on after the password changed")
		}
	}

	if ctx.Err() != nil {
		t.Error("the terminal stayed open after the password changed")
	}
}

// A credential signs in with a code taken to a browser; the tokens it gets stay the
// server's own.
func TestSignIn(t *testing.T) {
	d := newDesk(t)

	var (
		cr     config.Credential
		device upstream.Device
		cfg    config.Config
	)

	d.ok("POST", "/api/credentials", fmt.Sprintf(`{"name":"Signs in","method":"http",
		"apis":["responses"],"baseURL":%q,"auth":"oauth","oauth":{"deviceURL":%q,"tokenURL":%q,
		"clientID":"gy"}}`, d.up.URL+"/v1", d.up.URL+"/device", d.up.URL+"/token"), &cr)

	next := d.listen(0)

	d.ok("POST", "/api/credentials/"+cr.ID+"/signin", "", &device)

	if device.Code != "WDJB-MJHT" || device.URL != "https://example.com/device" ||
		time.Until(time.UnixMilli(device.Expires)) < 50*time.Second {
		t.Errorf("shown %+v", device)
	}

	var ended map[string]string

	m := next()
	for m.Event != "signin" {
		m = next()
	}

	json.Unmarshal(m.Data, &ended)

	if ended["credential"] != cr.ID || ended["error"] != "" {
		t.Errorf("told %s", m.Data)
	}

	held := d.s.Config.Snapshot().Credential(cr.ID).OAuth
	if held.Access != "a1" || held.Refresh != "r1" || time.Until(held.Expires) < 59*time.Minute {
		t.Errorf("holds %+v", held)
	}

	// The page sees until when, and nothing else; what it saves leaves the tokens be.
	d.ok("GET", "/api/config", "", &cfg)

	i := len(cfg.Credentials) - 1
	if shown := cfg.Credentials[i].OAuth; shown.Access != "" || shown.Refresh != "" ||
		!shown.Expires.Equal(held.Expires) {
		t.Errorf("the page is shown %+v", shown)
	}

	cfg.Credentials[i].Name = "Renamed"
	edited, _ := json.Marshal(cfg.Credentials[i])
	d.ok("PUT", "/api/credentials/"+cr.ID, string(edited), nil)

	if kept := d.s.Config.Snapshot().Credential(cr.ID); kept.Name != "Renamed" ||
		kept.OAuth.Access != "a1" || kept.OAuth.Refresh != "r1" {
		t.Errorf("after a save it holds %+v", kept.OAuth)
	}

	status, said := d.call("POST", "/api/credentials/"+d.account("keyed")+"/signin", "", nil)
	if status != 400 || said != "keyed has a key and does not sign in" {
		t.Errorf("signing in a credential with a key: %d %s", status, said)
	}
}

// Tailscale is set through its own call; the settings form leaves it be.
func TestTailscale(t *testing.T) {
	d := newDesk(t)

	var state struct {
		Tailscale tailnet.Status `json:"tailscale"`
	}

	d.ok("GET", "/api/state", "", &state)

	if state.Tailscale.State != "off" {
		t.Errorf("a node never started is %+v", state.Tailscale)
	}

	status, said := d.call("PUT", "/api/tailscale", `{"hostname":"gy.router"}`, nil)
	if status != 400 || !strings.Contains(said, "Tailscale hostname") {
		t.Errorf("a hostname with a dot: %d %s", status, said)
	}

	d.ok("PUT", "/api/tailscale", `{"hostname":"router-2","funnel":true}`, nil)
	d.ok("PUT", "/api/settings", `{"requireKey":true,"tailscale":{"hostname":"other"}}`, nil)

	if ts := d.s.Config.Snapshot().Settings.Tailscale; ts.Hostname != "router-2" || !ts.Funnel {
		t.Errorf("the settings form changed Tailscale to %+v", ts)
	}
}

func TestCerts(t *testing.T) {
	dir := t.TempDir()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	expires := time.Now().Add(90 * 24 * time.Hour).Truncate(time.Second)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: expires,
		DNSNames: []string{"llm.example.test"}}

	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	privDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	// autocert keeps the key first, then the chain
	cached := append(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privDER}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)

	if err := os.MkdirAll(filepath.Join(dir, "acme"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "acme", "llm.example.test"), cached, 0o600); err != nil {
		t.Fatal(err)
	}

	s := &Server{Dir: dir, Domains: []string{"llm.example.test", "new.example.test"},
		Tailnet: &tailnet.Node{}}

	got := s.certs(t.Context())
	want := []cert{
		{Name: "llm.example.test", By: "ACME", Until: expires.UnixMilli()},
		{Name: "new.example.test", By: "ACME"}, // none issued yet
	}

	if !slices.Equal(got, want) {
		t.Errorf("certs: %+v, want %+v", got, want)
	}
}

// What a model leaves unsaid is filled in, what it says stays, and all of it can be undone.
func TestDiscover(t *testing.T) {
	d := newDesk(t)
	a, b := d.account("a"), d.account("b")

	d.ok("POST", "/api/models", fmt.Sprintf(`[
		{"id":"blank","targets":[{"credential":%q,"model":"good"}]},
		{"id":"own","targets":[{"credential":%q,"model":"good"}],"meta":{"context":7},"efforts":{"low":"l"}},
		{"id":"unasked","targets":[{"credential":%[1]q,"model":"good"}]},
		{"id":"nobody","targets":[{"credential":%[1]q,"model":"bad"}]},
		{"id":"combo","targets":[{"use":"blank"}]},
		{"id":"told","targets":[{"credential":%[1]q,"model":"good"}],"meta":{"output":["text"]}}]`, a, b), nil)

	var got struct {
		Undo    string   `json:"undo"`
		Filled  []string `json:"filled"`
		Unknown []string `json:"unknown"`
	}

	const asked = `["blank","own","nobody","combo","told"]`
	d.ok("POST", "/api/discover", asked, &got)

	if said := fmt.Sprint(got.Filled, got.Unknown); said != "[blank own told] [nobody]" {
		t.Errorf("filled in and unknown: %s", said)
	}

	models := func() []config.Model { return d.s.Config.Snapshot().Models }

	blank, own := models()[0], models()[1]
	if blank.Meta.Context != 1000 || blank.Meta.Name != "Good" || len(blank.Efforts) != 2 {
		t.Errorf("one that said nothing: %+v", blank)
	}

	if own.Meta.Context != 7 || own.Meta.MaxOutput != 100 || own.Efforts["low"] != "l" ||
		len(own.Efforts) != 1 {
		t.Errorf("one that said something: %+v", own)
	}

	if blank, told := models()[0], models()[5]; !blank.Meta.Reasoning || told.Meta.Reasoning || len(told.Efforts) != 0 {
		t.Errorf("reasoning, unsaid and turned off: %+v, %+v", blank, told)
	}

	if models()[2].Meta.Context != 0 || models()[4].Meta.Context != 0 {
		t.Error("others were filled in too")
	}

	d.ok("POST", "/api/undo/"+got.Undo, "", nil)

	if models()[0].Meta.Context != 0 || len(models()[0].Efforts) != 0 {
		t.Errorf("undone, it is %+v", models()[0])
	}

	d.ok("POST", "/api/discover", asked, nil)

	got.Undo = ""
	d.ok("POST", "/api/discover", asked, &got)

	if got.Undo != "" || len(got.Filled) != 0 {
		t.Errorf("with nothing left to fill in: %+v", got)
	}

	if status, _ := d.call("POST", "/api/discover", `["gone"]`, nil); status != 404 {
		t.Errorf("one that is not there: %d", status)
	}
}

// The name a model had before can be kept beside the new one, for the keys that had it.
func TestAlias(t *testing.T) {
	d := newDesk(t)

	targets := fmt.Sprintf(`"targets":[{"credential":%q,"model":"good"}]`, d.account("a"))
	d.ok("POST", "/api/models", `[{"id":"smart","hidden":true,`+targets+`}]`, nil)
	d.ok("POST", "/api/keys", `{"name":"one","enabled":true,"models":["smart"]}`, nil)
	d.ok("PUT", "/api/models/smart", `{"id":"clever","hidden":true,`+targets+`}`, nil)
	d.ok("POST", "/api/alias", `{"id":"smart","of":"clever"}`, nil)

	c := d.s.Config.Snapshot()
	if len(c.Models) != 2 || c.Models[1].Targets[0].Use != "clever" || !c.Models[1].Hidden ||
		!c.Keys[0].Allows("smart") || !c.Keys[0].Allows("clever") {
		t.Errorf("with its old name kept: %+v, %+v", c.Models, c.Keys)
	}

	if status, _ := d.call("POST", "/api/alias", `{"id":"clever","of":"clever"}`, nil); status != 400 {
		t.Errorf("a name that is taken: %d", status)
	}

	d.ok("POST", "/api/models", `[{"id":"zai/glm",`+targets+`}]`, nil)
	for _, models := range []string{`"zai/*"`, `"!paid/*","!g*"`, `"other"`} {
		d.ok("POST", "/api/keys", `{"name":"folder","enabled":true,"models":[`+models+`]}`, nil)
	}
	d.ok("POST", "/api/alias", `{"id":"glm","of":"zai/glm"}`, nil)

	keys := d.s.Config.Snapshot().Keys
	for i, want := range []string{"zai/* glm", "!paid/* !g*", "other"} {
		if got := strings.Join(keys[i+1].Models, " "); got != want {
			t.Errorf("a key may use %s, not %s", got, want)
		}
	}
}

// undoable is the answer to a change that can be undone.
type undoable struct {
	Undo string `json:"undo"`
}

// What was deleted comes back with all that went with it, until something else is changed.
func TestUndo(t *testing.T) {
	d := newDesk(t)
	first := d.account("first")

	d.ok("POST", "/api/models", fmt.Sprintf(
		`[{"id":"one","targets":[{"credential":%q,"model":"m"}]},{"id":"both","targets":[{"use":"one"}]}]`,
		first), nil)

	count := func() (models, credentials int) {
		c := d.s.Config.Snapshot()
		return len(c.Models), len(c.Credentials)
	}

	var gone, later undoable
	undo := func(id string) int {
		status, _ := d.call("POST", "/api/undo/"+id, "", nil)
		return status
	}

	d.ok("DELETE", "/api/credentials/"+first, "", &gone)

	if models, credentials := count(); models != 0 || credentials != 0 {
		t.Fatalf("%d models and %d credentials after deleting the only one", models, credentials)
	}

	if status, _ := d.call("POST", "/api/import", `{"models":[{"id":"x"}]}`, nil); status != http.StatusBadRequest {
		t.Fatalf("an import that does not hold together: %d", status)
	}

	if status := undo(gone.Undo); status != http.StatusOK {
		t.Errorf("undoing it after a refused change: %d", status)
	}

	if models, credentials := count(); models != 2 || credentials != 1 {
		t.Errorf("%d models and %d credentials after undoing it", models, credentials)
	}

	if key := d.s.Config.Snapshot().Credentials[0].Key; key != "k" {
		t.Errorf("the credential came back with the key %q", key)
	}

	if status := undo(gone.Undo); status != http.StatusBadRequest {
		t.Errorf("undoing it twice: %d", status)
	}

	d.ok("POST", "/api/move", `{"models":["one"],"to":"folder"}`, &gone)

	if status := undo(gone.Undo); status != http.StatusOK {
		t.Errorf("undoing a move: %d", status)
	}

	c := d.s.Config.Snapshot()
	if c.Models[0].ID != "one" || c.Models[1].Targets[0].Use != "one" {
		t.Errorf("after undoing a move: %+v", c.Models)
	}

	d.ok("DELETE", "/api/models", `["both"]`, &gone)
	d.ok("DELETE", "/api/models", `["one"]`, &later)

	if status := undo(gone.Undo); status != http.StatusBadRequest {
		t.Errorf("undoing the one before the last: %d", status)
	}

	if first, then := undo(later.Undo), undo(gone.Undo); first != http.StatusOK || then != http.StatusOK {
		t.Errorf("undoing the last, then the one before it: %d, %d", first, then)
	}

	if models, _ := count(); models != 2 {
		t.Errorf("%d models after undoing both", models)
	}

	d.ok("DELETE", "/api/models", `["one"]`, &later)
	d.account("second")

	if status := undo(later.Undo); status != http.StatusBadRequest {
		t.Errorf("undoing it after another change: %d", status)
	}

	if models, credentials := count(); models != 0 || credentials != 2 {
		t.Errorf("%d models and %d credentials, want none and both", models, credentials)
	}
}

// GYROUTER_PASSWORD may be the password or its bcrypt hash, and counts on the first start only.
func TestSetup(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("open sesame"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	for _, given := range []string{"open sesame", string(hash)} {
		cfg, err := config.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}

		for _, v := range []string{given, "another"} {
			t.Setenv("GYROUTER_PASSWORD", v)
			if err := Setup(cfg, slog.New(slog.DiscardHandler)); err != nil {
				t.Fatal(err)
			}
		}

		set := cfg.Snapshot().Settings
		if bcrypt.CompareHashAndPassword([]byte(set.Password), []byte("open sesame")) != nil || set.Secret == "" {
			t.Errorf("%s does not let the password in", given)
		}
	}
}
