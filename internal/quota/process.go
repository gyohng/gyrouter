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

var claudeWindows = map[string]string{"five_hour": span(5, "hour"), "seven_day": span(1, "week")}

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

	for _, name := range slices.Sorted(maps.Keys(said)) {
		w := said[name]
		name = cmp.Or(claudeWindows[name], name)

		r.Quotas = append(r.Quotas, Quota{name, w.Used * 100, 100, "%", w.ResetsAt * 1000})
	}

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

// script reads what a tracker's own command printed: a reading, as it is.
func script(out []byte) (Reading, error) {
	var r Reading

	return r, parse(out, &r)
}
