package route

import (
	"cmp"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/dialect"
)

// Class is what kind of failure an attempt ended in. It decides what cools down, for how
// long, and which status the client sees if nothing else answers.
type Class string

const (
	Quota      Class = "quota"
	RateLimit  Class = "rate_limit"
	Overloaded Class = "overloaded"
	Auth       Class = "auth"
	NotFound   Class = "not_found"
	Server     Class = "server"
	Network    Class = "network"
	Request    Class = "request"
	Cancelled  Class = "cancelled" // the client went away
)

// Failure is an attempt that gave no answer.
type Failure struct {
	Class  Class
	Status int           // the upstream's; 0 when it never answered
	Wait   time.Duration // when the upstream said to come back; 0 when it did not say
	Final  bool          // part of an answer already reached the client: nobody else can take over
	Silent bool          // the upstream had all the time the policy gives and said nothing

	Unfit   bool // a refusal of gyrouter's own: this target does not take it, another may
	Lasting bool // asking again will not help until somebody does something, or for long

	dialect.Error
}

// phrases is what an upstream's own error says that its status does not. Checked top to
// bottom against the error's type, code and message, lower-cased, _ read as a space.
var phrases = []struct {
	class Class
	says  []string
}{
	{RateLimit, []string{"not your usage limit"}},
	{Quota, []string{
		"insufficient quota", "exceeded your current quota", "quota exceeded", "credit balance",
		"insufficient credit", "insufficient balance", "balance has run out", "balance exhausted",
		"usage limit", "weekly limit", "monthly limit", "quota reached", "add credits", "余额", "额度",
		"hit your session limit", "hit your limit", "monthly spend limit", // Claude Code's
		"opus limit", "sonnet limit", "fable limit", "out of usage credits", "out of extra usage",
	}},
	{RateLimit, []string{"rate limit", "too many requests", "resource exhausted",
		"resource has been exhausted", "限流"}},
	{Overloaded, []string{"overloaded", "over capacity", "high demand", "server is busy"}},
	{Auth, []string{
		"not logged in", "not signed in", "please run /login", "authentication failed",
		"sign in again",                      // Codex, whose login has run out
		"is not installed: it is on no path", // a CLI that is to be, before it is signed in
	}},
	{NotFound, []string{
		"model not found", "no such model", "unknown model", "model permission blocked",
		"access to model", "access to the model", "access to this model",
		"not yet include access to",
	}},
}

// itself is an error about this one request whatever its status: OpenRouter answers 403 to
// a prompt that moderation flagged and 404 to an image it cannot fetch; OpenAI answers 404 to
// an item_reference that another project stored, Anthropic to a thread that has expired, and
// OpenAI 403 or 404 to a model that is for something else.
var itself = regexp.MustCompile(
	`"flagged_input"\s*:|"error_type"\s*:\s*"(content_policy_violation|refusal|image_not_found)"` +
		`|Item with id '[^']*' not found|"error_code"\s*:\s*"thread_` +
		`|not allowed to (sample|generate embeddings) from this model|not a chat model`)

// tooLong is how upstreams say that a conversation is more than the model takes: OpenAI,
// Anthropic, Z.ai, Gemini, xAI, Kimi, llama.cpp, and the CLIs of Codex and Grok.
var tooLong = regexp.MustCompile(`(?i)context.length.exceeded|maximum (context|prompt) length` +
	`|prompt is too long|prompt exceeds max length|input token count.*exceeds` +
	`|exceeds the (context window|available context size)|exceeded model token limit` +
	`|(out of room in|too large for) the model's context window`)

// IsTooLong tells a request refused for its length.
func (f *Failure) IsTooLong() bool { return f.Class == Request && tooLong.MatchString(f.Text()) }

// Classify turns an upstream's refusal into a Failure. A status of 200 is an error that
// arrived inside a stream.
func Classify(status int, h http.Header, body []byte, now time.Time) *Failure {
	f := &Failure{Status: status, Error: *dialect.ParseError(body)}

	f.Class = byStatus(status, f.Type)
	if c, ok := says(f.Text()); ok {
		f.Class = c
	}
	if f.Class == Server && tooLong.MatchString(f.Text()) { // a CLI has no status to say it with
		f.Class = Request
	}
	if itself.Match(body) {
		f.Class = Request
	}

	// A quota is spent until it is renewed. Retry-After says only when to ask again; when
	// the quota comes back, only the answer itself can say.
	if f.Class == Quota {
		h = nil
	}

	f.Wait = stated(h, body, now)

	return f
}

// says finds the class an error's own words name.
func says(text string) (Class, bool) {
	text = strings.ToLower(strings.ReplaceAll(text, "_", " "))

	for _, p := range phrases {
		for _, s := range p.says {
			if strings.Contains(text, s) {
				return p.class, true
			}
		}
	}

	return "", false
}

func byStatus(status int, kind string) Class {
	switch {
	case status == 402:
		return Quota
	case status == 429:
		return RateLimit
	case status == 529, status == 503:
		return Overloaded
	case status == 401, status == 403:
		return Auth
	case status == 404:
		return NotFound
	case status/100 == 4:
		return Request
	case status/100 != 2:
		return Server
	}

	// Inside a stream there is no status, only the error's type.
	switch {
	case strings.Contains(kind, "invalid_request"):
		return Request
	case strings.Contains(kind, "authentication"), strings.Contains(kind, "permission"):
		return Auth
	case strings.Contains(kind, "not_found"):
		return NotFound
	}

	return Server
}

var (
	waitField = regexp.MustCompile(
		`"(resets_at|resets_in_seconds|retry_after|retryDelay|quotaResetDelay)"\s*:\s*"?([^",}\s]+)`)
	waitPhrase = regexp.MustCompile(
		`(?i)(?:try again in|retry after|resets? in)\s+((?:\d+(?:\.\d+)?\s*[a-z]+\s*)+)`)
	waitMoment = regexp.MustCompile(`resets at (\d[\dT:+Z-]+)`)
	waitClock  = regexp.MustCompile(`[Tt]ry again at (?:(\w+ \d+)[a-z]{2}, (\d{4}) )?(\d+:\d\d [AP]M)`)
	waitPart   = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*([a-z]+)`)
)

// stated is how long the upstream said to stay away, or 0 when it did not say.
func stated(h http.Header, body []byte, now time.Time) time.Duration {
	wait := fromHeaders(h, now)
	if wait == 0 {
		wait = fromBody(body, now)
	}

	if wait > 0 && wait < time.Second {
		wait = time.Second
	}

	return max(wait, 0)
}

func fromHeaders(h http.Header, now time.Time) time.Duration {
	if ms, err := strconv.ParseFloat(h.Get("retry-after-ms"), 64); err == nil {
		return time.Duration(ms * float64(time.Millisecond))
	}

	if v := h.Get("retry-after"); v != "" {
		if at, err := http.ParseTime(v); err == nil {
			return at.Sub(now)
		}

		return seconds(v)
	}

	// The reset of the limit that ran out, the latest if several did; else the first given.
	// A limit may name its window, x-ratelimit-reset-requests-day, and reset in seconds.
	var given, out time.Duration
	for _, name := range slices.Sorted(maps.Keys(h)) {
		limit, ok := strings.CutPrefix(strings.ToLower(name), "x-ratelimit-reset-")
		if !ok {
			continue
		}

		v := h.Get(name)
		d, err := time.ParseDuration(v)
		if err != nil {
			d = lapse(v, now)
		}

		switch {
		case h.Get("x-ratelimit-remaining-"+limit) == "0":
			out = max(out, d)
		case given == 0:
			given = d
		}
	}

	return cmp.Or(out, given)
}

func fromBody(body []byte, now time.Time) time.Duration {
	if m := waitField.FindSubmatch(body); m != nil {
		name, v := string(m[1]), string(m[2])

		switch name {
		case "resets_at":
			return until(v, now)
		case "resets_in_seconds", "retry_after":
			return seconds(v)
		}

		d, _ := time.ParseDuration(v)

		return d
	}

	if m := waitMoment.FindSubmatch(body); m != nil {
		return until(string(m[1]), now)
	}

	if m := waitClock.FindStringSubmatch(string(body)); m != nil {
		return untilClock(m[1], m[2], m[3], now)
	}

	m := waitPhrase.FindSubmatch(body)
	if m == nil {
		return 0
	}

	var total time.Duration

	for _, part := range waitPart.FindAllStringSubmatch(strings.ToLower(string(m[1])), -1) {
		n, _ := strconv.ParseFloat(part[1], 64)
		total += time.Duration(n * float64(unit(part[2])))
	}

	return total
}

// untilClock reads a moment as Codex words it, by the clock of this machine: 9:58 PM, with the
// day, Dec 26, and the year where that is not today.
func untilClock(day, year, clock string, now time.Time) time.Duration {
	if day == "" {
		day, year = now.Format("Jan 2"), now.Format("2006")
	}

	at, err := time.ParseInLocation("Jan 2 2006 3:04 PM", day+" "+year+" "+clock, now.Location())
	if err != nil {
		return 0
	}

	return at.Sub(now)
}

// unit reads s, sec, seconds, m, min, minutes and the like.
func unit(word string) time.Duration {
	switch {
	case strings.HasPrefix(word, "ms"), strings.HasPrefix(word, "milli"):
		return time.Millisecond
	case word[0] == 's':
		return time.Second
	case word[0] == 'm':
		return time.Minute
	case word[0] == 'h':
		return time.Hour
	case word[0] == 'd':
		return 24 * time.Hour
	}

	return 0
}

func seconds(v string) time.Duration {
	n, _ := strconv.ParseFloat(v, 64)

	return time.Duration(n * float64(time.Second))
}

// lapse reads a wait given in seconds, or by the moment it ends.
func lapse(v string, now time.Time) time.Duration {
	if n, err := strconv.ParseFloat(v, 64); err == nil && n <= 1e9 {
		return seconds(v)
	}

	return max(until(v, now), 0)
}

// until reads a moment given as a date or as a Unix time in seconds or milliseconds.
func until(v string, now time.Time) time.Duration {
	if at, err := time.Parse(time.RFC3339, v); err == nil {
		return at.Sub(now)
	}

	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0
	}

	if n > 1e12 {
		n /= 1000
	}

	whole, frac := math.Modf(n)

	return time.Unix(int64(whole), int64(frac*1e9)).Sub(now)
}
