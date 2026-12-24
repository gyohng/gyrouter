package quota

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A limit travels as three headers. OpenAI and those who follow it name the part first,
// x-ratelimit-remaining-tokens; Anthropic names it last, anthropic-ratelimit-tokens-remaining.
var limitHeader = regexp.MustCompile(
	`^(?:x-ratelimit-(limit|remaining|reset)-(.+)|anthropic-ratelimit-(.+)-(limit|remaining|reset))$`)

// limits reads the rate-limit headers a credential's latest response carried.
func limits(last seen) Reading {
	if last.header == nil {
		return Reading{
			Error: "No answer that states its limits has come from this credential yet.",
			At:    time.Now().UnixMilli(),
		}
	}

	stated := map[string]map[string]string{} // by what is limited, then by part

	for name, v := range last.header {
		m := limitHeader.FindStringSubmatch(strings.ToLower(name))
		if m == nil {
			continue
		}

		part, what := m[1]+m[4], m[2]+m[3]
		if stated[what] == nil {
			stated[what] = map[string]string{}
		}

		stated[what][part] = v[0]
	}

	// Cerebras states each limit per minute, hour and day: shortest first.
	order := slices.Sorted(maps.Keys(stated))
	slices.SortStableFunc(order, func(a, b string) int {
		a, ap := per(a)
		b, bp := per(b)

		return cmp.Or(strings.Compare(a, b), cmp.Compare(periods[ap], periods[bp]))
	})

	r := Reading{At: last.at.UnixMilli()}

	for _, what := range order {
		s := stated[what]

		limit, err := strconv.ParseFloat(s["limit"], 64)
		if err != nil {
			continue
		}

		left, _ := strconv.ParseFloat(s["remaining"], 64)

		unit := "requests"
		if strings.Contains(what, "tokens") {
			unit = "tokens"
		}

		// input-tokens reads Input tokens, tokens-day Tokens per day; and some state more
		// left than their limit.
		base, period := per(what)
		name := strings.ToUpper(base[:1]) + strings.ReplaceAll(base[1:], "-", " ")
		if period != "" {
			name = fmt.Sprintf("%s per %s", name, period)
		}

		used := max(limit-left, 0)

		r.Quotas = append(r.Quotas, Quota{name, used, limit, unit, resetAt(s["reset"], last.at)})
	}

	return r
}

var periods = map[string]time.Duration{"minute": time.Minute, "hour": time.Hour, "day": 24 * time.Hour}

// per splits the window off what a limit counts: tokens-day and tokens-per-day are tokens per day.
func per(what string) (base, period string) {
	i := strings.LastIndex(what, "-")
	if i < 0 || periods[what[i+1:]] == 0 {
		return what, ""
	}

	return strings.TrimSuffix(what[:i], "-per"), what[i+1:]
}

// resetAt reads when a limit resets: a time, also in Unix seconds, a length of time like 6m0s, or
// seconds. A nought says nothing of it.
func resetAt(v string, from time.Time) int64 {
	if at, err := time.Parse(time.RFC3339, v); err == nil {
		return at.UnixMilli()
	}

	if n, err := strconv.ParseFloat(v, 64); err == nil && n > 1e9 {
		return int64(n * 1000)
	}

	d, err := time.ParseDuration(v)
	if err != nil {
		d, err = time.ParseDuration(v + "s")
	}

	if err != nil || d == 0 {
		return 0
	}

	return from.Add(d).UnixMilli()
}
