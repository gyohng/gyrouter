package quota

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// show writes a reading on one line: its plan, each figure as "name used/limit unit @reset",
// its note, and why it refuses.
func show(r Reading) string {
	var parts []string

	if r.Plan != "" {
		parts = append(parts, r.Plan)
	}

	for _, q := range r.Quotas {
		parts = append(parts,
			fmt.Sprintf("%s %g/%g %s @%d", q.Name, q.Amount, q.Limit, q.Unit, q.ResetAt))
	}

	if r.Note != "" {
		parts = append(parts, r.Note)
	}

	if r.Refused != "" {
		parts = append(parts, "refused: "+r.Refused)
	}

	return strings.Join(parts, "; ")
}

func TestKinds(t *testing.T) {
	tests := []struct {
		name, kind, body, want string
	}{
		{
			"a key with a limit", "openrouter",
			`{"data":{"label":"sk-or-…","limit":50,"limit_remaining":12.5,"limit_reset":"monthly",
			"usage":37.5,"usage_daily":1.25,"usage_weekly":9,"usage_monthly":37.5,"is_free_tier":false,
			"budgets":[{"scope":"workspace","reset_interval":"daily","resets_at":"2026-12-24T00:00:00Z"},
			{"scope":"key_limit","reset_interval":"monthly","resets_at":"2027-01-01T00:00:00.000Z"}]}}`,
			"Key limit, 1 month 37.5/50 USD @1798761600000; Today, UTC 1.25/0 USD @0; This week 9/0 USD @0; " +
				"This month 37.5/0 USD @0",
		},
		{
			"a key without one", "openrouter",
			`{"data":{"limit":null,"limit_remaining":null,"limit_reset":null,"usage":3,
			"usage_daily":0,"usage_weekly":1,"usage_monthly":3,"is_free_tier":true}}`,
			"Free tier; Today, UTC 0/0 USD @0; This week 1/0 USD @0; This month 3/0 USD @0",
		},
		{
			"a coding plan", "zai",
			`{"code":200,"msg":"ok","success":true,"data":{"level":"max","limits":[
			{"type":"TOKENS_LIMIT","unit":3,"number":5,"percentage":12,"nextResetTime":1798000000000},
			{"type":"TOKENS_LIMIT","unit":6,"number":1,"percentage":40,"nextResetTime":1798500000000},
			{"type":"TIME_LIMIT","unit":5,"number":1,"percentage":3,"nextResetTime":1799000000000,
			"usage":4000,"currentValue":120,"remaining":3880}]}}`,
			"max; 5 hours 12/100 % @1798000000000; 1 week 40/100 % @1798500000000; " +
				"Tools, 1 month 3/100 % @1799000000000",
		},
		{
			"a balance in strings", "deepseek",
			`{"is_available":false,"balance_infos":[{"currency":"USD","total_balance":"0.02",
			"granted_balance":"0.00","topped_up_balance":"0.02"}]}`,
			"Balance 0.02/0 USD @0; refused: The balance is not enough to make a call",
		},
		{
			"a balance", "moonshot",
			`{"code":0,"data":{"available_balance":49.5,"voucher_balance":46.5,"cash_balance":3},
			"scode":"0x0","status":true}`,
			"Balance 49.5/0 USD @0",
		},
		{
			"two windows, the nearer first", "kimi",
			`{"usage":{"limit":"100","used":"50","remaining":"50","resetTime":"2026-12-24T00:00:00Z"},
			"usages":{"limit_7d":{"used_ratio":0.5,"reset_time":"2026-12-24T00:00:00Z"},
			"limit_5h":{"used_ratio":0.25,"reset_time":"2026-12-20T20:00:00Z"},
			"limit_month_code":{"used_ratio":0.75,"reset_time":"2026-12-25T00:00:00Z"},
			"limit_month_total":{"used_ratio":1,"reset_time":"2026-12-25T00:00:00Z"}}}`,
			"5 hours 25/100 % @1797796800000; 7 days 50/100 % @1798070400000; " +
				"Month 100/100 % @1798156800000; Month, code 75/100 % @1798156800000",
		},
		{
			"a window that has not begun", "kimi",
			`{"usages":{"limit_5h":{"used_ratio":0,"reset_time":null}}}`, "5 hours 0/100 % @0",
		},
		{
			"what is left, counted", "minimax",
			`{"model_remains":[{"model_name":"MiniMax-M2","current_interval_total_count":4500,
			"current_interval_usage_count":4400,"end_time":1798008000,
			"current_weekly_total_count":0,"current_weekly_usage_count":0}],
			"base_resp":{"status_code":0,"status_msg":"success"}}`,
			"MiniMax-M2, 5 hours 100/4500 requests @1798008000000",
		},
		{
			"a week of a subscription, and money beside it", "grok",
			`{"subscription_tier":"SuperGrok","config":{"creditUsagePercent":37.5,"currentPeriod":
			{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-12-17T00:00:00Z",
			"end":"2026-12-24T00:00:00Z"},"onDemandCap":{"val":5000},"onDemandUsed":{"val":"1250"},
			"prepaidBalance":{"val":300},"isUnifiedBillingUser":true,
			"billingPeriodEnd":"2027-01-01T00:00:00Z"}}`,
			"SuperGrok; 1 week 37.5/100 % @1798070400000; On demand 12.5/50 USD @1798761600000; " +
				"Prepaid 3/0 USD @0",
		},
		{
			"an account that says nothing", "grok",
			`{"config":{"onDemandCap":{"val":0},"onDemandUsed":{}}}`,
			"",
		},
		{
			"a prepaid balance spent", "grok",
			`{"config":{"prepaidBalance":{"val":0}}}`,
			"Prepaid 0/0 USD @0",
		},
		{
			"a balance spent", "moonshot",
			`{"code":0,"data":{"available_balance":0}}`,
			"Balance 0/0 USD @0; refused: The balance is not enough to make a call",
		},
		{
			"a key whose limit never resets", "openrouter",
			`{"data":{"limit":5,"limit_remaining":5,"limit_reset":null,
			"budgets":[{"scope":"key_limit","reset_interval":null,"resets_at":null}]}}`,
			"Key limit 0/5 USD @0; Today, UTC 0/0 USD @0; This week 0/0 USD @0; This month 0/0 USD @0",
		},
		{"no balance stated", "moonshot", `{"code":0,"data":{}}`, ""},
		{
			"credits bought and spent", "abliteration",
			`{"data":{"total_credits":50.0,"total_usage":0.25}}`,
			"Balance 49.75/0 USD @0",
		},
		{"no credits stated", "abliteration", `{"data":{}}`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.kind+": "+tt.name, func(t *testing.T) {
			got, err := kinds[tt.kind].read([]byte(tt.body))
			if err != nil {
				t.Fatal(err)
			}

			if show(got) != tt.want {
				t.Errorf("got  %s\nwant %s", show(got), tt.want)
			}
		})
	}
}

func TestRefusals(t *testing.T) {
	tests := []struct {
		kind, body, want string
	}{
		{"zai", `{"code":401,"msg":"token expired","success":false}`, "token expired"},
		{"minimax", `{"base_resp":{"status_code":1004,"status_msg":"login fail"}}`, "login fail"},
		{"kimi", `<html>`, "not what this kind reads"},
	}

	for _, tt := range tests {
		_, err := kinds[tt.kind].read([]byte(tt.body))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.kind, err, tt.want)
		}
	}
}

func TestHeaders(t *testing.T) {
	at := time.UnixMilli(1797789600000) // 2026-12-20T18:00:00Z

	tests := []struct {
		name   string
		header map[string]string
		want   string
	}{
		{
			"the part first, the reset a length of time",
			map[string]string{
				"x-ratelimit-limit-requests": "500", "x-ratelimit-remaining-requests": "499",
				"x-ratelimit-reset-requests": "120ms",
				"x-ratelimit-limit-tokens":   "30000", "x-ratelimit-remaining-tokens": "29000",
				"x-ratelimit-reset-tokens": "6m0s",
			},
			"Requests 1/500 requests @1797789600120; Tokens 1000/30000 tokens @1797789960000",
		},
		{
			"the part last, the reset a time",
			map[string]string{
				"anthropic-ratelimit-input-tokens-limit":     "400000",
				"anthropic-ratelimit-input-tokens-remaining": "390000",
				"anthropic-ratelimit-input-tokens-reset":     "2026-12-20T18:01:00Z",
				"anthropic-ratelimit-unified-status":         "allowed",
			},
			"Input tokens 10000/400000 tokens @1797789660000",
		},
		{
			"windows in the name, shortest first, a reset in seconds",
			map[string]string{
				"x-ratelimit-limit-requests-day": "14400", "x-ratelimit-remaining-requests-day": "14000",
				"x-ratelimit-reset-requests-day":    "3600.5",
				"x-ratelimit-limit-requests-minute": "30", "x-ratelimit-remaining-requests-minute": "29",
				"x-ratelimit-limit-tokens-hour": "9000", "x-ratelimit-remaining-tokens-hour": "8000",
			},
			"Requests per minute 1/30 requests @0; Requests per day 400/14400 requests @1797793200500; " +
				"Tokens per hour 1000/9000 tokens @0",
		},
		{
			"the reset a Unix time, or a nought",
			map[string]string{
				"x-ratelimit-limit-requests": "120", "x-ratelimit-remaining-requests": "119",
				"x-ratelimit-reset-requests":       "0",
				"x-ratelimit-limit-tokens-per-day": "9000", "x-ratelimit-remaining-tokens-per-day": "0",
				"x-ratelimit-reset-tokens-per-day": "1797793200",
			},
			"Requests 1/120 requests @0; Tokens per day 9000/9000 tokens @1797793200000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r Reader

			h := http.Header{}
			for name, v := range tt.header {
				h.Set(name, v)
			}

			h.Set("Content-Type", "application/json")
			r.Seen("a", h)

			last := r.headers["a"]
			if len(last.header) != len(tt.header) {
				t.Errorf("kept %v", last.header)
			}

			last.at = at

			if got := show(limits(last)); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}

	if got := limits(seen{}); got.Error == "" {
		t.Error("a credential nothing has come from yet has limits to show")
	}
}

// What was stated before a restart stands until the credential answers again.
func TestStated(t *testing.T) {
	trackers := []config.Tracker{{Kind: "headers", Credential: "a"}, {Kind: "headers", Credential: "b"},
		{Kind: "moonshot", Credential: "a"}}

	left := func(n string) http.Header {
		return http.Header{"X-Ratelimit-Limit-Requests": {"10"}, "X-Ratelimit-Remaining-Requests": {n}}
	}

	var was, is Reader
	was.Seen("a", left("9"))
	is.Restore(was.Stated(trackers))

	if got := show(is.stated("headers", "a")); got != "Requests 1/10 requests @0" {
		t.Errorf("after a restart: %s", got)
	}
	if got := is.stated("headers", "b"); got.Error == "" {
		t.Errorf("one that never answered: %+v", got)
	}

	is.Seen("a", left("4"))
	if got := show(is.stated("headers", "a")); got != "Requests 6/10 requests @0" {
		t.Errorf("after another answer: %s", got)
	}

	// The pages are told of it once.
	told := []config.Tracker{{ID: "1", Kind: "headers", Credential: "a"}, {ID: "2", Kind: "headers", Credential: "b"}}
	if news := is.News(told); len(news) != 1 || show(news["1"]) != "Requests 6/10 requests @0" {
		t.Errorf("news %+v", news)
	}
	if news := is.News(told); len(news) != 0 {
		t.Errorf("told again %+v", news)
	}

	is.read = map[string]Reading{"3": {Plan: "max", At: 1}}
	told = append(told, config.Tracker{ID: "3", Kind: "zai"}, config.Tracker{ID: "4", Kind: "zai"})
	if known := is.Known(told); known["3"].Plan != "max" || known["4"].At != 0 ||
		show(known["1"]) != "Requests 6/10 requests @0" {
		t.Errorf("known %+v", known)
	}

	var next Reader
	next.Restore(is.Stated(told))
	if known := next.Known(told); known["3"].Plan != "max" {
		t.Errorf("known after a restart: %+v", known)
	}
}

// A page left while its trackers are read leaves the reading, not its own going away.
func TestLeft(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"code":0,"data":{"available_balance":49.5}}`)
	}))
	defer up.Close()

	ctx, leave := context.WithCancel(t.Context())
	leave()

	cr := &config.Credential{ID: "a", Method: "http", Auth: "key", Key: "k", BaseURL: up.URL}

	got := new(Reader).Read(ctx, config.Tracker{ID: "t", Kind: "moonshot"}, cr)
	if got.Error != "" || len(got.Quotas) != 1 {
		t.Errorf("read for a page that was left: %+v", got)
	}
}

func TestKimiRefuses(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"past the month", 429, `{"error":{"message":"Your organization's Extra Usage balance ` +
			`has run out.","type":"exceeded_current_quota_error"}}`,
			"Your organization's Extra Usage balance has run out."},
		{"in good standing", 400, `{"error":{"message":"max_tokens must be positive",` +
			`"type":"invalid_request_error"}}`, ""},
		{"only busy", 429, `{"error":{"message":"Rate limit reached","type":"rate_limit_error"}}`, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var asked string
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				asked = r.URL.Path + " " + string(body)

				w.WriteHeader(tt.status)
				io.WriteString(w, tt.body)
			}))
			defer up.Close()

			cr := &config.Credential{Method: "http", Auth: "key", Key: "k", BaseURL: up.URL + "/coding/v1"}

			if got := refuses(t.Context(), cr); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}

			if !strings.HasPrefix(asked, "/coding/v1/chat/completions ") ||
				!strings.Contains(asked, `"max_tokens":-1`) {
				t.Errorf("asked %s", asked)
			}
		})
	}
}

func TestFigures(t *testing.T) {
	const said = `{"ok":true,"data":{"2026":"a year","left":"12.50","used":7.5,"max":20,` +
		`"by":[{"sum":1},{"sum":2}]}}`

	for _, tt := range []struct {
		name string
		t    config.Tracker
		want string
	}{
		{"a balance", config.Tracker{Left: "data.left"}, "Balance 12.5/0 USD @0"},
		{"a balance of its own unit", config.Tracker{Left: "data.by.1.sum", Unit: "EUR"}, "Balance 2/0 EUR @0"},
		{"spent", config.Tracker{Used: "data.used"}, "Used 7.5/0 USD @0"},
		{"spent of a limit", config.Tracker{Used: "data.used", Limit: "data.max"}, "Used 7.5/20 USD @0"},
		{"left of a limit", config.Tracker{Left: "data.left", Limit: "data.max"}, "Used 7.5/20 USD @0"},
		{"left and spent", config.Tracker{Left: "data.left", Used: "data.used"}, "Used 7.5/20 USD @0"},
		{"what is not there", config.Tracker{Left: "data.gone"}, "the answer has no number at data.gone"},
	} {
		got, err := picked(tt.t, []byte(said))
		if err != nil {
			got.Note = err.Error()
		}

		if show(got) != tt.want {
			t.Errorf("%s: %s, want %s", tt.name, show(got), tt.want)
		}
	}
}

// What an address answers is read off the credential's own host, or off another.
func TestBalances(t *testing.T) {
	mayAsk := true

	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer k", r.URL.Path == "/api/v1/credits" && !mayAsk:
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/api/v1/credits":
			io.WriteString(w, `{"data":{"total_credits":50,"total_usage":8}}`)
		case r.URL.Path == "/api/v1/key":
			io.WriteString(w, `{"data":{"usage_daily":1}}`)
		case r.URL.Path == "/mine":
			io.WriteString(w, `{"left":3}`)
		}
	}))
	defer up.Close()

	cr := &config.Credential{Method: "http", Auth: "key", Key: "k", BaseURL: up.URL + "/api/v1"}
	const spent = "Today, UTC 1/0 USD @0; This week 0/0 USD @0; This month 0/0 USD @0"

	for _, tt := range []struct {
		t      config.Tracker
		mayAsk bool
		want   string
	}{
		{config.Tracker{Kind: "openrouter"}, true, "Balance 42/0 USD @0; " + spent},
		{config.Tracker{Kind: "openrouter"}, false, spent},
		{config.Tracker{Kind: "url", URL: "/mine", Left: "left"}, true, "Balance 3/0 USD @0"},
		{config.Tracker{Kind: "url", URL: up.URL + "/mine", Left: "left"}, true, "Balance 3/0 USD @0"},
	} {
		mayAsk = tt.mayAsk

		if got := new(Reader).Again(t.Context(), tt.t, cr); show(got) != tt.want {
			t.Errorf("%+v: %s %s, want %s", tt.t, show(got), got.Error, tt.want)
		}
	}
}
