// Package quota reads what an upstream says about its own limits. A tracker's kind is where
// to ask and how to read the answer; every kind answers in the same shape.
package quota

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
	"github.com/gyohng/gyrouter/internal/route"
	"github.com/gyohng/gyrouter/internal/upstream"
)

// Quota is one figure of an account: an amount used of a limit, or, where the upstream
// names no limit, an amount by itself — a balance, or what was spent.
type Quota struct {
	Name    string  `json:"name"`
	Amount  float64 `json:"amount"`
	Limit   float64 `json:"limit"`
	Unit    string  `json:"unit"`             // % | tokens | requests | a currency
	ResetAt int64   `json:"resetAt,omitzero"` // unix ms
}

// Reading is what one tracker showed when it was last read.
type Reading struct {
	Plan   string  `json:"plan,omitzero"`
	Quotas []Quota `json:"quotas"`
	Note   string  `json:"note,omitzero"`
	// Refused is why the account answers no request, whatever the figures say: in the words it
	// refused one with, or for a balance that is too small.
	Refused string `json:"refused,omitzero"`
	Error   string `json:"error,omitzero"` // why there is nothing to show
	At      int64  `json:"at"`             // unix ms; of the response, for the headers kind

	// HasRoom is set by a kind that tells of everything an account can be refused for, when
	// none of it is spent.
	HasRoom bool `json:"-"`
}

// kind is a path on the host a credential points at, and what its answer says.
type kind struct {
	path string
	read func(body []byte) (Reading, error)
}

var kinds = map[string]kind{
	"openrouter":   {"/api/v1/key", openrouter},
	"zai":          {"/api/monitor/usage/quota/limit", zai},
	"deepseek":     {"/user/balance", deepseek},
	"moonshot":     {"/v1/users/me/balance", moonshot},
	"kimi":         {"/coding/v1/usages", kimi},
	"minimax":      {"/v1/api/openplatform/coding_plan/remains", minimax},
	"grok":         {"/v1/billing?format=credits", grok},
	"abliteration": {"/v1/credits", credits},
}

// fresh is how long a reading is good for: opening the page twice asks an upstream once.
const fresh = time.Minute

// Reader reads trackers and keeps what they said. The zero value is ready, for the kinds
// that ask over HTTP.
type Reader struct {
	Local *upstream.Local // runs the kinds that ask a process

	mu      sync.Mutex
	read    map[string]Reading // by tracker
	asked   map[string]int     // by tracker: how often it was read
	headers map[string]seen    // by credential: what its latest response said of limits
	before  map[string]Reading // what Stated said before a restart

	told map[string]int64 // by tracker: when what News last told of it was said
}

type seen struct {
	header http.Header
	at     time.Time
}

// Seen is shown the headers of every upstream response, and keeps the ones that speak of
// limits: the headers kind reads traffic that is passing anyway.
func (r *Reader) Seen(credential string, h http.Header) {
	kept := http.Header{}

	for name, v := range h {
		if strings.Contains(strings.ToLower(name), "ratelimit-") {
			kept[name] = v
		}
	}

	if len(kept) == 0 {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.headers == nil {
		r.headers = map[string]seen{}
	}

	r.headers[credential] = seen{kept, time.Now()}
}

// isStated tells the kinds that ask nothing, and read what the answers passing through say.
func isStated(kind string) bool {
	return kind == "headers" || kind == "claude"
}

// stated is what a credential's latest answer said of its limits, or what one had said
// before a restart, until it answers again.
func (r *Reader) stated(kind, credential string) Reading {
	r.mu.Lock()
	last, before := r.headers[credential], r.before[kind+"/"+credential]
	r.mu.Unlock()

	var got Reading
	if kind == "claude" {
		got = windows(r.Local.Windows(credential))
	} else {
		got = limits(last)
	}

	if got.Error != "" && before.At != 0 {
		return before
	}

	return got
}

// News is what answers have said of the limits these trackers show since it was last asked.
// It is for one caller, who tells the pages.
func (r *Reader) News(trackers []config.Tracker) map[string]Reading {
	news := map[string]Reading{}
	if r.told == nil {
		r.told = map[string]int64{}
	}

	for _, t := range trackers {
		if !isStated(t.Kind) {
			continue
		}

		got := r.stated(t.Kind, t.Credential)
		if got.Error == "" && got.At > r.told[t.ID] {
			news[t.ID], r.told[t.ID] = got, got.At
		}
	}

	return news
}

// Stated is what these trackers last showed, for Restore to put back after a restart: what
// answers have said by kind/credential, what was asked for by tracker.
func (r *Reader) Stated(trackers []config.Tracker) map[string]Reading {
	all := map[string]Reading{}

	for _, t := range trackers {
		if !isStated(t.Kind) {
			if got := r.kept(t.ID); got.At != 0 && got.Error == "" {
				all[t.ID] = got
			}

			continue
		}

		if got := r.stated(t.Kind, t.Credential); got.Error == "" {
			all[t.Kind+"/"+t.Credential] = got
		}
	}

	return all
}

// Known is what these trackers were last seen to show, by their ids, without asking anyone.
func (r *Reader) Known(trackers []config.Tracker) map[string]Reading {
	known := map[string]Reading{}

	for _, t := range trackers {
		got := r.kept(t.ID)
		if isStated(t.Kind) {
			got = r.stated(t.Kind, t.Credential)
		}

		if got.At != 0 {
			known[t.ID] = got
		}
	}

	return known
}

// kept is what a tracker showed when it was last read, before a restart or since.
func (r *Reader) kept(tracker string) Reading {
	r.mu.Lock()
	defer r.mu.Unlock()

	if got, ok := r.read[tracker]; ok {
		return got
	}

	return r.before[tracker]
}

func (r *Reader) Restore(stated map[string]Reading) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.before = stated
}

// Read answers with a tracker's reading: the one kept while it is fresh, a new one otherwise.
func (r *Reader) Read(ctx context.Context, t config.Tracker, cr *config.Credential) Reading {
	if kept := r.kept(t.ID); time.Since(time.UnixMilli(kept.At)) < fresh {
		return kept
	}

	return r.Again(ctx, t, cr)
}

// Again reads a tracker anew. A failure is a reading too, and says why in words.
func (r *Reader) Again(ctx context.Context, t config.Tracker, cr *config.Credential) Reading {
	if isStated(t.Kind) {
		return r.stated(t.Kind, cr.ID)
	}

	r.mu.Lock()
	if r.asked == nil {
		r.read, r.asked = map[string]Reading{}, map[string]int{}
	}

	r.asked[t.ID]++
	turn := r.asked[t.ID]
	r.mu.Unlock()

	// The reading is kept for whoever looks next, so it goes on when the page is left.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()

	var (
		got Reading
		err error
	)

	switch t.Kind {
	case "agy":
		command, _, _ := strings.Cut(cr.Command, " acp") // an agent's usage is told beside it
		got, err = r.run(ctx, cr, agy, append(strings.Fields(command), "usage", "--json")...)
	case "codex":
		var said []byte
		if said, err = r.Local.CodexLimits(ctx, cr); err == nil {
			got, err = codex(said)
		}
	case "script":
		got, err = r.run(ctx, cr, script, "sh", "-c", t.Command)
	case "url":
		got, err = fetch(ctx, cr, t.URL, func(body []byte) (Reading, error) { return picked(t, body) })
	default:
		got, err = ask(ctx, t.Kind, cr)
	}

	if err == nil && t.Kind == "kimi" {
		got.Refused = refuses(ctx, cr)
	}

	// Not every key may ask for the account's balance.
	if err == nil && t.Kind == "openrouter" {
		if all, err := fetch(ctx, cr, "/api/v1/credits", credits); err == nil {
			got.Quotas = append(all.Quotas, got.Quotas...)
		}
	}

	if err != nil {
		got = Reading{Error: err.Error()}
	}

	got.At = time.Now().UnixMilli()

	r.mu.Lock()
	defer r.mu.Unlock()

	// One asked for later may be of a tracker edited since, and may have come first.
	if turn == r.asked[t.ID] {
		r.read[t.ID] = got
	}

	return got
}

// run reads what a command, run as the credential's requests are, has to say.
func (r *Reader) run(
	ctx context.Context, cr *config.Credential, read func([]byte) (Reading, error), argv ...string,
) (Reading, error) {
	out, err := r.Local.Output(ctx, cr, argv...)
	if err != nil {
		return Reading{}, err
	}

	return read(out)
}

func ask(ctx context.Context, name string, cr *config.Credential) (Reading, error) {
	k, ok := kinds[name]
	if !ok {
		return Reading{}, fmt.Errorf("there is no %q kind of tracker", name)
	}

	return fetch(ctx, cr, k.path, k.read)
}

// fetch reads what an address answers, or a path on the credential's host.
func fetch[T any](
	ctx context.Context, cr *config.Credential, address string, read func([]byte) (T, error),
) (T, error) {
	var none T

	base, err := url.Parse(cr.BaseURL)
	if err != nil || base.Host == "" {
		return none, fmt.Errorf("%s has no base URL to ask at", cr.Name)
	}

	at, err := base.Parse(address)
	if err != nil {
		return none, err
	}

	res, err := upstream.Get(ctx, cr, at.String())
	if err != nil {
		return none, err
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return none, err
	}

	if res.StatusCode/100 != 2 {
		message := dialect.ParseError(body).Message
		said := fmt.Sprintf("%s answered %d: %s", at.Host, res.StatusCode, message)

		return none, errors.New(strings.TrimRight(said, ": \n"))
	}

	return read(body)
}

// refuses asks Kimi Code for an answer it will not give. An account past its month's total
// is refused for that before the request is read; one in good standing is refused the
// max_tokens of -1, and spends nothing either way. It returns the quota refusal, or "".
func refuses(ctx context.Context, cr *config.Credential) string {
	const model = "kimi-for-coding"

	ask := []byte(`{"model":"` + model + `","max_tokens":-1,"messages":[{"role":"user","content":"."}]}`)

	res, err := upstream.Post(ctx, cr, model, "/chat/completions", "application/json", ask, nil)
	if err != nil {
		return ""
	}
	defer res.Body.Close()

	said, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
	if res.StatusCode/100 == 2 {
		return ""
	}

	if f := route.Classify(res.StatusCode, res.Header, said, time.Now()); f.Class == route.Quota {
		return f.Message
	}

	return ""
}

// parse reads an answer into v, and says so when the answer is some other kind's.
func parse(body []byte, v any) error {
	if json.Unmarshal(body, v) == nil {
		return nil
	}

	said := bytes.TrimSpace(body)
	if len(said) == 0 {
		return errors.New("the answer is empty")
	}

	return fmt.Errorf("the answer is not what this kind reads: %.200s", said)
}
