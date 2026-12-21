package store

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Request is one request as the log keeps it.
type Request struct {
	ID         int64          `json:"id"`
	TS         int64          `json:"ts"`         // unix ms at arrival
	Key        string         `json:"key"`        // the key's id
	Model      string         `json:"model"`      // the model asked for
	Served     string         `json:"served"`     // the model that answered; another under a combo
	Credential string         `json:"credential"` // the id of the credential that answered
	Upstream   string         `json:"upstream"`   // the model's name there
	API        string         `json:"api"`        // chat | responses | messages | embeddings | …
	Stream     bool           `json:"stream"`
	Status     int            `json:"status"` // what the client got
	Error      string         `json:"error"`  // the class of the failure; "" for none
	Attempts   int            `json:"attempts"`
	Trace      jsontext.Value `json:"trace"`      // every attempt, its outcome and timing
	TTFT       int64          `json:"ttft"`       // ms to the first byte the client was sent
	Duration   int64          `json:"duration"`   // ms
	Input      int            `json:"input"`      // uncached
	Output     int            `json:"output"`     //
	CacheRead  int            `json:"cacheRead"`  //
	CacheWrite int            `json:"cacheWrite"` //
	Reasoning  int            `json:"reasoning"`  // part of output
	Cost       float64        `json:"cost"`       // USD, priced when logged
	Client     string         `json:"client"`     // the address the request came from

	Bodies *Bodies `json:"-"` // kept beside the row when bodies are logged
}

const columns = `ts, key, model, served, credential, upstream, api, stream, status, error,
	attempts, trace, ttft, duration, input, output, cache_read, cache_write, reasoning, cost,
	client`

// The trace is JSON in bytes, and bytes would be stored as a blob.
const insertRequest = `INSERT INTO requests (` + columns + `) VALUES
	(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CAST(? AS TEXT), ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// fields are the columns of a row, in order: what an insert writes and a select reads into.
func (r *Request) fields() []any {
	return []any{
		&r.TS, &r.Key, &r.Model, &r.Served, &r.Credential, &r.Upstream, &r.API, &r.Stream,
		&r.Status, &r.Error, &r.Attempts, (*[]byte)(&r.Trace), &r.TTFT, &r.Duration,
		&r.Input, &r.Output, &r.CacheRead, &r.CacheWrite, &r.Reasoning, &r.Cost, &r.Client,
	}
}

// Query picks rows of the log: a window of time, narrowed to one key, model, credential,
// class of error or outcome, or to the rows that mention a text.
type Query struct {
	From, To time.Time // To may be zero: up to now

	Key, Model, Credential, Error, Text string

	Outcome string // one of outcomes

	Before int64 // rows older than this id; 0 for the newest
}

// outcomes are the ways a request ends that the log can be narrowed to. One that fell back
// was answered, but not at the first attempt; a client that went away is no failure.
var outcomes = map[string]string{
	"ok":       "error = ''",
	"failed":   "error NOT IN ('', 'cancelled')",
	"fellback": "error = '' AND attempts > 1",
}

// Requests returns up to 300 rows, the newest first.
func (s *Store) Requests(q Query) ([]Request, error) {
	where, args := []string{"ts >= ?"}, []any{q.From.UnixMilli()}

	add := func(cond string, vals ...any) {
		where, args = append(where, cond), append(args, vals...)
	}

	if !q.To.IsZero() {
		add("ts < ?", q.To.UnixMilli())
	}

	if q.Before > 0 {
		add("id < ?", q.Before)
	}

	for col, v := range map[string]string{
		"key": q.Key, "credential": q.Credential, "error": q.Error,
	} {
		if v != "" {
			add(col+" = ?", v)
		}
	}

	if cond, ok := outcomes[q.Outcome]; ok {
		add(cond)
	}

	if q.Model != "" {
		add("(model = ? OR served = ?)", q.Model, q.Model)
	}

	if q.Text != "" {
		like := "%" + q.Text + "%"
		add("(model LIKE ? OR served LIKE ? OR upstream LIKE ? OR trace LIKE ? OR client LIKE ?)",
			like, like, like, like, like)
	}

	rows, err := s.r.Query(`SELECT id, `+columns+` FROM requests WHERE `+
		strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT 300`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Request

	for rows.Next() {
		var r Request
		if err := rows.Scan(append([]any{&r.ID}, r.fields()...)...); err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	return out, rows.Err()
}

// Count is how many requests the log holds.
func (s *Store) Count() (n int, err error) {
	return n, s.r.QueryRow(`SELECT COUNT(*) FROM requests`).Scan(&n)
}

// Sum is the traffic of one group in one stretch of time.
type Sum struct {
	Group []string `json:"group"` // one value for each column grouped by
	T     int64    `json:"t"`     // where the stretch starts, unix ms; 0 when time is not cut up

	Requests   int     `json:"requests"`
	Errors     int     `json:"errors"`   // a client that went away is not one
	FellBack   int     `json:"fellBack"` // answered, but not at the first attempt
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cacheRead"`
	CacheWrite int     `json:"cacheWrite"`
	Reasoning  int     `json:"reasoning"`
	Cost       float64 `json:"cost"`
	TTFT       float64 `json:"ttft"`     // mean ms, over the requests that were answered
	Duration   float64 `json:"duration"` // mean ms
}

// Groups are the columns analytics can be grouped by.
var Groups = []string{"key", "model", "served", "credential", "api", "error", "client"}

// Analytics sums the log between two times, grouped by any of Groups and, with a bucket,
// by stretches of that length. There is no second store to keep in step: it is one query.
func (s *Store) Analytics(from, to time.Time, by []string, bucket time.Duration) ([]Sum, error) {
	for _, col := range by {
		if !slices.Contains(Groups, col) {
			return nil, fmt.Errorf("cannot group by %q", col)
		}
	}

	// Stretches are counted from the start of the window, so whoever asks decides where a
	// day begins.
	t := "0"
	if ms := bucket.Milliseconds(); ms > 0 {
		t = fmt.Sprintf("(ts - %[1]d) / %[2]d * %[2]d + %[1]d", from.UnixMilli(), ms)
	}

	cols := strings.Join(append([]string{"t"}, by...), ", ")

	rows, err := s.r.Query(`SELECT `+t+` AS `+cols+`, COUNT(*), SUM(`+outcomes["failed"]+`),
			SUM(`+outcomes["fellback"]+`), SUM(input), SUM(output), SUM(cache_read),
			SUM(cache_write), SUM(reasoning), SUM(cost), COALESCE(AVG(NULLIF(ttft, 0)), 0),
			AVG(duration)
		FROM requests WHERE ts >= ? AND ts < ?
		GROUP BY `+cols+` ORDER BY `+cols, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Sum

	for rows.Next() {
		sum := Sum{Group: make([]string, len(by))}

		into := []any{&sum.T}
		for i := range by {
			into = append(into, &sum.Group[i])
		}

		into = append(into, &sum.Requests, &sum.Errors, &sum.FellBack, &sum.Input, &sum.Output,
			&sum.CacheRead, &sum.CacheWrite, &sum.Reasoning, &sum.Cost, &sum.TTFT, &sum.Duration)

		if err := rows.Scan(into...); err != nil {
			return nil, err
		}

		out = append(out, sum)
	}

	return out, rows.Err()
}
