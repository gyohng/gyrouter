package quota

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/upstream"
)

// A limit of some models only comes by an id. Which models those are was found by asking them.
var claudeWindows = map[string]string{
	"five_hour": span(5, "hour"), "seven_day": span(1, "week"),
	"264d05e766ec": span(1, "week") + ", Fable",
}

// windows reads what Claude Code last said of its subscription, which it does as it
// answers: like the headers kind, traffic that is passing anyway.
func windows(said map[string]upstream.Window, at time.Time) Reading {
	if len(said) == 0 {
		return Reading{
			Error: "Claude Code states its limits as it answers, and has not answered yet.",
			At:    time.Now().UnixMilli(),
		}
	}

	r := Reading{At: at.UnixMilli()}

	var some []Quota // the limits of some models only, which come last

	for _, name := range slices.Sorted(maps.Keys(said)) {
		w := said[name]
		q := Quota{cmp.Or(claudeWindows[name], name), w.Used * 100, 100, "%", w.ResetsAt * 1000}

		if !w.IsScoped {
			r.Quotas = append(r.Quotas, q)
			continue
		}

		q.Name = cmp.Or(claudeWindows[name], "some models")
		some = append(some, q)
	}

	r.Quotas = append(r.Quotas, some...)

	return r
}

// agy reads `agy usage --json`: a table inside a string, to a line a group of models, a
// window, how much of it is left and when it resets.
func agy(out []byte) (Reading, error) {
	var got struct {
		Status   string `json:"status"`
		Response string `json:"response"`
		Error    string `json:"error"`
	}

	if err := parse(out, &got); err != nil {
		return Reading{}, err
	}

	if got.Status != "SUCCESS" {
		return Reading{}, errors.New(cmp.Or(got.Error, got.Response, got.Status))
	}

	var r Reading

	for line := range strings.Lines(got.Response) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) < 3 {
			continue
		}

		left, err := strconv.ParseFloat(strings.TrimSuffix(f[2], "%"), 64)
		if err != nil {
			continue
		}

		window := strings.ToLower(strings.TrimSuffix(f[1], " Limit Remaining"))
		q := Quota{Name: f[0] + ", " + window, Amount: 100 - left, Limit: 100, Unit: "%"}

		if len(f) > 3 {
			if resets, err := time.Parse(time.RFC3339, f[3]); err == nil {
				q.ResetAt = resets.UnixMilli()
			}
		}

		r.Quotas = append(r.Quotas, q)
	}

	return r, nil
}

// codex reads the windows of codex app-server: a pair to each limit the account is under,
// told apart by their length.
func codex(out []byte) (Reading, error) {
	type window struct {
		Used    float64 `json:"usedPercent"`
		Minutes int     `json:"windowDurationMins"`
		Resets  int64   `json:"resetsAt"`
	}
	type limit struct {
		Name      string  `json:"limitName"`
		Primary   *window `json:"primary"`
		Secondary *window `json:"secondary"`

		// what no window shows, such as credits that ran out
		Reached     string `json:"rateLimitReachedType"`
		IsOverSpend bool   `json:"spendControlReached"`
	}

	var got struct {
		Limit  limit            `json:"rateLimits"`
		Limits map[string]limit `json:"rateLimitsByLimitId"`
	}

	if err := parse(out, &got); err != nil {
		return Reading{}, err
	}

	limits := []limit{got.Limit}
	if len(got.Limits) > 0 {
		limits = nil
		for _, id := range slices.Sorted(maps.Keys(got.Limits)) {
			limits = append(limits, got.Limits[id])
		}
	}

	r := Reading{HasRoom: true}

	for _, l := range limits {
		if l.Reached != "" || l.IsOverSpend {
			r.HasRoom = false
		}

		for _, w := range []*window{l.Primary, l.Secondary} {
			if w == nil {
				continue
			}

			name := lasting(w.Minutes)
			if l.Name != "" {
				name = l.Name + ", " + name
			}

			r.Quotas = append(r.Quotas, Quota{name, w.Used, 100, "%", w.Resets * 1000})
			r.HasRoom = r.HasRoom && w.Used < 100
		}
	}

	if len(r.Quotas) == 0 {
		return Reading{}, errors.New("Codex states no limits for this account")
	}

	return r, nil
}

// lasting names a window by its length in the largest unit that measures it.
func lasting(minutes int) string {
	switch {
	case minutes == 0:
		return "limit"
	case minutes%(7*24*60) == 0:
		return span(minutes/(7*24*60), "week")
	case minutes%(24*60) == 0:
		return span(minutes/(24*60), "day")
	case minutes%60 == 0:
		return span(minutes/60, "hour")
	}

	return span(minutes, "minute")
}

// script reads what a tracker's own command printed: a reading, as it is.
func script(out []byte) (Reading, error) {
	var r Reading

	return r, parse(out, &r)
}
