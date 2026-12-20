package quota

import (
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

	r := Reading{At: last.at.UnixMilli()}

	for _, what := range slices.Sorted(maps.Keys(stated)) {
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

		// input-tokens reads Input tokens; and some state more left than their limit.
		name := strings.ToUpper(what[:1]) + strings.ReplaceAll(what[1:], "-", " ")
		used := max(limit-left, 0)

		r.Quotas = append(r.Quotas, Quota{name, used, limit, unit, resetAt(s["reset"], last.at)})
	}

	return r
}

// resetAt reads when a limit resets: a time, a length of time like 6m0s, or seconds.
func resetAt(v string, from time.Time) int64 {
	if at, err := time.Parse(time.RFC3339, v); err == nil {
		return at.UnixMilli()
	}

	d, err := time.ParseDuration(v)
	if err != nil {
		d, err = time.ParseDuration(v + "s")
	}

	if err != nil {
		return 0
	}

	return from.Add(d).UnixMilli()
}
