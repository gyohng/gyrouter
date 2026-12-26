package route

import (
	"net/http"
	"testing"
	"time"
)

func TestClassify(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		status int
		header map[string]string
		body   string
		class  Class
		wait   time.Duration
	}{
		{name: "payment required", status: 402, class: Quota},
		{name: "too many", status: 429, class: RateLimit},
		{name: "anthropic overloaded", status: 529, class: Overloaded},
		{name: "unavailable", status: 503, class: Overloaded},
		{name: "bad key", status: 401, class: Auth},
		{name: "forbidden", status: 403, class: Auth},
		{name: "no such path", status: 404, class: NotFound},
		{name: "a flagged prompt", status: 403, class: Request, body: `{"error":{"code":403,` +
			`"message":"Flagged","metadata":{"reasons":["violence"],"flagged_input":"…"}}}`},
		{name: "a refused prompt", status: 403, class: Request, body: `{"error":{"code":403,` +
			`"message":"Refused","metadata":{"error_type":"content_policy_violation"}}}`},
		{name: "a chat with an embedding model", status: 403, class: Request, body: `{"error":{` +
			`"message":"You are not allowed to sample from this model","type":"invalid_request_error"}}`},
		{name: "an embedding by a chat model", status: 403, class: Request, body: `{"error":{` +
			`"message":"You are not allowed to generate embeddings from this model"}}`},
		{name: "a chat with a speech model", status: 404, class: Request, body: `{"error":{` +
			`"message":"This is not a chat model and thus not supported in the v1/chat/completions ` +
			`endpoint.","type":"invalid_request_error","param":"model","code":null}}`},
		{name: "a model not open to the account", status: 403, class: NotFound, body: `{"error":{` +
			`"message":"Your team does not have access to the model grok-5.","type":"permission_error"}}`},
		{name: "a model outside the GLM plan", status: 429, class: NotFound, body: `{"error":{` +
			`"code":"1311","message":"Your plan does not yet include access to GLM-5"}}`},
		{name: "an item stored elsewhere", status: 404, class: Request, body: `{"error":{` +
			`"type":"invalid_request_error","message":"Item with id 'rs_1' not found."}}`},
		{name: "an expired thread", status: 404, class: Request, body: `{"type":"error","error":{` +
			`"type":"not_found_error","message":"No thread","details":{"error_code":"thread_not_found"}}}`},
		{name: "a missing image", status: 404, class: Request, body: `{"error":{"code":404,` +
			`"message":"No image","metadata":{"error_type":"image_not_found"}}}`},
		{name: "bad gateway", status: 502, class: Server},
		{name: "bad request", status: 400, body: `{"error":{"message":"messages is required"}}`,
			class: Request},
		{
			name:   "a 429 that is really the quota",
			status: 429,
			body:   `{"error":{"type":"insufficient_quota","message":"You exceeded your current quota"}}`,
			class:  Quota,
		},
		{
			name:   "a 400 about the balance",
			status: 400,
			body:   `{"type":"error","error":{"message":"Your credit balance is too low"}}`,
			class:  Quota,
		},
		{
			name:   "a 400 that is a missing model",
			status: 400,
			body:   `{"error":{"code":"model_not_found","message":"The model does not exist"}}`,
			class:  NotFound,
		},
		{name: "a model blocked for a Groq project", status: 403, class: NotFound,
			body: `{"error":{"message":"The model is blocked at the project level.",` +
				`"type":"permissions_error","code":"model_permission_blocked_project"}}`},
		{
			name:   "a 500 that is an overload",
			status: 500,
			body:   `{"error":{"message":"The server is busy, please retry"}}`,
			class:  Overloaded,
		},
		{name: "kimi out of extra usage", status: 429, class: Quota,
			header: map[string]string{"retry-after": "30"}, // when to ask again, not when it lifts
			body: `{"error":{"message":"Your organization's Extra Usage balance has run out.",` +
				`"type":"rate_limit_error"}}`},
		{name: "grok build out of balance", status: 429, class: Quota,
			body: `{"error":{"message":"Grok Build usage balance exhausted"}}`},
		{name: "balance in Chinese", status: 400, body: `{"error":{"message":"账户余额不足"}}`,
			class: Quota},
		{
			name:   "overloaded inside a stream",
			status: 200,
			body:   `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			class:  Overloaded,
		},
		{
			name:   "a refusal inside a stream",
			status: 200,
			body:   `{"error":{"type":"invalid_request_error","message":"prompt is too long"}}`,
			class:  Request,
		},
		{name: "a CLI whose login ran out", status: 200, class: Auth,
			body: "Your access token could not be refreshed. Please log out and sign in again."},
		{name: "Codex out of room", status: 200, class: Request,
			body: "Codex ran out of room in the model's context window. Start a new thread."},
		{name: "a conversation too long for Claude Code", status: 200, class: Request,
			body: "Prompt is too long"},
		{name: "Claude's passing throttle", status: 200, class: RateLimit,
			body: "Server is temporarily limiting requests (not your usage limit)"},
		{name: "Antigravity's quota", status: 200, class: Quota, body: "Individual quota reached."},
		{name: "Antigravity's throttle", status: 200, class: RateLimit,
			body: "Resource has been exhausted (e.g. check quota)."},
		{name: "a CLI that is not there", status: 200, class: Auth,
			body: "claude is not installed: it is on no PATH this credential has"},
		{name: "anything else inside a stream", status: 200, body: `{"error":"boom"}`, class: Server},
		{
			name:   "the user's words are not the upstream's",
			status: 400,
			body:   `{"error":{"message":"bad schema"},"input":"explain the rate limit"}`,
			class:  Request,
		},

		{name: "retry-after-ms", status: 429, header: map[string]string{"retry-after-ms": "2500"},
			class: RateLimit, wait: 2500 * time.Millisecond},
		{name: "retry-after seconds", status: 429, header: map[string]string{"retry-after": "20"},
			class: RateLimit, wait: 20 * time.Second},
		{
			name:   "retry-after date",
			status: 429,
			header: map[string]string{"retry-after": "Sun, 20 Dec 2026 12:01:30 GMT"},
			class:  RateLimit,
			wait:   90 * time.Second,
		},
		{
			name:   "reset header",
			status: 429,
			header: map[string]string{"x-ratelimit-reset-tokens": "1m30s"},
			class:  RateLimit,
			wait:   90 * time.Second,
		},
		{
			name:   "a reset header that is a Unix time",
			status: 429,
			header: map[string]string{"x-ratelimit-reset-tokens": "1797768090"},
			class:  RateLimit,
			wait:   90 * time.Second,
		},
		{
			name:   "the reset of the limit that ran out",
			status: 429,
			header: map[string]string{
				"x-ratelimit-reset-requests": "2s", "x-ratelimit-remaining-requests": "40",
				"x-ratelimit-reset-tokens": "1m30s", "x-ratelimit-remaining-tokens": "0",
			},
			class: RateLimit,
			wait:  90 * time.Second,
		},
		{
			name:   "a window's own reset, in seconds",
			status: 429,
			header: map[string]string{
				"x-ratelimit-reset-requests-minute":     "20.5",
				"x-ratelimit-remaining-requests-minute": "3",
				"x-ratelimit-reset-requests-day":        "3600.5",
				"x-ratelimit-remaining-requests-day":    "0",
			},
			class: RateLimit,
			wait:  3600*time.Second + 500*time.Millisecond,
		},
		{
			name:   "resets_at",
			status: 429,
			body:   `{"error":{"type":"usage_limit_reached","resets_at":1798027200}}`,
			class:  Quota,
			wait:   3 * 24 * time.Hour,
		},
		{name: "resets_in_seconds", status: 429, body: `{"error":{"resets_in_seconds":7200}}`,
			class: RateLimit, wait: 2 * time.Hour},
		{
			name:   "claude's moment, as the CLI driver words it",
			status: 429,
			body:   `You've hit your usage limit · resets at 2026-12-23T13:00:00+01:00`,
			class:  Quota,
			wait:   3 * 24 * time.Hour,
		},
		{
			name:   "claude's session limit",
			status: 429,
			body:   `rate_limit: You've hit your session limit · resets at 2026-12-23T13:00:00+01:00`,
			class:  Quota,
			wait:   3 * 24 * time.Hour,
		},
		{
			name:   "claude's limit on one model",
			status: 429,
			body:   `rate_limit: You've hit your Opus limit · resets at 2026-12-23T13:00:00+01:00`,
			class:  Quota,
			wait:   3 * 24 * time.Hour,
		},
		{
			name:   "google's retryDelay",
			status: 429,
			body:   `[{"error":{"status":"RESOURCE_EXHAUSTED","details":[{"retryDelay":"34s"}]}}]`,
			class:  RateLimit,
			wait:   34 * time.Second,
		},
		{
			name:   "try again in",
			status: 429,
			body:   `{"error":{"message":"Rate limit reached. Please try again in 1m2.5s."}}`,
			class:  RateLimit,
			wait:   62500 * time.Millisecond,
		},
		{
			name:   "Codex's moment on another day",
			status: 200,
			body: "You've hit your usage limit. Visit https://chatgpt.com/settings/usage to purchase " +
				"more credits or try again at Dec 23rd, 2026 9:58 PM.",
			class: Quota,
			wait:  81*time.Hour + 58*time.Minute,
		},
		{name: "Codex's moment today", status: 200, class: Quota, wait: 9*time.Hour + 58*time.Minute,
			body: "You've hit your usage limit. Try again at 9:58 PM."},
		{
			name:   "resets in, spelled out",
			status: 429,
			body:   `{"error":{"message":"Weekly limit reached, resets in 3 hours 20 minutes"}}`,
			class:  Quota,
			wait:   200 * time.Minute,
		},
		{name: "under a second is a second", status: 429,
			body: `{"error":{"message":"try again in 120ms"}}`, class: RateLimit, wait: time.Second},
		{name: "a date already past", status: 429,
			header: map[string]string{"retry-after": "Sun, 20 Dec 2026 11:00:00 GMT"}, class: RateLimit},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := http.Header{}
			for k, v := range tt.header {
				h.Set(k, v)
			}

			f := Classify(tt.status, h, []byte(tt.body), now)
			if f.Class != tt.class || f.Wait != tt.wait {
				t.Errorf("got %s, wait %v; want %s, wait %v", f.Class, f.Wait, tt.class, tt.wait)
			}
		})
	}
}
