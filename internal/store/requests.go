package store

import (
	"cmp"
	"database/sql/driver"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"modernc.org/sqlite"
)

// SQLite's own lower() knows the letters of ASCII alone.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("folded", 1,
		func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			text, _ := args[0].(string)
			return strings.ToLower(text), nil
		})
}

// Request is one request as the log keeps it.
type Request struct {
	ID         int64          `json:"id"`
	TS         int64          `json:"ts"`         // unix ms at arrival
	Key        string         `json:"key"`        // the key's id
	Model      string         `json:"model"`      // the model asked for
	Served     string         `json:"served"`     // the model that answered; another under a combo
	Credential string         `json:"credential"` // the id of the credential that answered, or failed last
	Upstream   string         `json:"upstream"`   // the model's name there
	API        string         `json:"api"`        // chat | responses | messages | embeddings | …
	Stream     bool           `json:"stream"`
	Status     int            `json:"status"`     // what the client got
	Error      string         `json:"error"`      // the class of the failure, or what kept it from an upstream; "" for none
	Attempts   int            `json:"attempts"`   // the targets asked or passed over, whatever the retries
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
	Speed      float64        `json:"speed"`      // output tokens a second; 0 for none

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

// timed is how much of a stream after its first byte is enough to time an answer by.
const timed = 250 // ms

// speed is output tokens a second, over the time the answer took to generate: the stream
// after its first byte when that is long enough to time, else the whole request.
func speed(output int, ttft, duration int64, stream bool) float64 {
	took := duration
	if stream && duration-ttft >= timed {
		took = duration - ttft
	}

	if output == 0 || took <= 0 {
		return 0
	}

	return float64(output) * 1000 / float64(took)
}

// took is speed's time to generate, in SQL.
var took = fmt.Sprintf(
	`CASE WHEN stream AND duration - ttft >= %d THEN duration - ttft ELSE duration END`, timed)

// Query picks rows of the log: a window of time, narrowed to one key, model, credential,
// class of error or outcome, or to the rows that mention a text.
type Query struct {
	From, To time.Time // To may be zero: up to now

	Key, Model, Credential, Error, Text string

	Outcome string // one of outcomes

	ID     int64 // this row alone; 0 for any
	Before int64 // rows that come after this one, the newest first; 0 for the first of them

	After, Until int64 // rows logged later than one, and no later than another; 0 for any, and -1 for none
}

// outcomes are the ways a request ends that the log can be narrowed to. One that fell back
// was answered, but not by the target whose turn it was; a client that went away is no failure.
var outcomes = map[string]string{
	"ok":       "error = ''",
	"failed":   "error NOT IN ('', 'cancelled')",
	"fellback": "error = '' AND attempts > 1",
}

// where is the query's condition on the requests table, and its arguments.
func (q Query) where() (string, []any) {
	where, args := []string{"ts >= ?"}, []any{q.From.UnixMilli()}

	add := func(cond string, vals ...any) {
		where, args = append(where, cond), append(args, vals...)
	}

	if !q.To.IsZero() {
		add("ts < ?", q.To.UnixMilli())
	}

	if q.ID > 0 {
		add("id = ?", q.ID)
	}

	if q.After > 0 {
		add("id > ?", q.After)
	}

	if q.Until != 0 {
		add("id <= ?", q.Until)
	}

	if q.Before > 0 {
		add("(ts, id) < (SELECT ts, id FROM requests WHERE id = ?)", q.Before)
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

	// The trace is JSON, where a quote in a message has a backslash before it.
	const said = `concat_ws(char(10), model, served, upstream, replace(trace, '\"', '"'), client)`

	for word := range strings.FieldsSeq(strings.ToLower(q.Text)) {
		add(`instr(folded(`+said+`), ?)`, word)
	}

	return strings.Join(where, " AND "), args
}

// Page is how many rows Requests hands out at a time.
const Page = 300

// Requests returns a page of rows, the newest first.
func (s *Store) Requests(q Query) ([]Request, error) {
	where, args := q.where()

	rows, err := s.r.Query(`SELECT id, `+columns+` FROM requests WHERE `+where+
		` ORDER BY ts DESC, id DESC LIMIT ?`, append(args, Page)...)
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

		r.Speed = speed(r.Output, r.TTFT, r.Duration, r.Stream)
		out = append(out, r)
	}

	return out, rows.Err()
}

// Count is how many requests the log holds.
func (s *Store) Count() (n int, err error) {
	return n, s.r.QueryRow(`SELECT COUNT(*) FROM requests`).Scan(&n)
}

// Last is the id of the row logged last, 0 when there is none.
func (s *Store) Last() (id int64, err error) {
	return id, s.r.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM requests`).Scan(&id)
}

// Answered is when each target last answered, by "<credential>/<upstream model>".
func (s *Store) Answered() (map[string]time.Time, error) {
	rows, err := s.r.Query(`SELECT credential || '/' || upstream, MAX(ts + duration) FROM requests
		WHERE credential != '' AND error = '' GROUP BY credential, upstream`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	last := map[string]time.Time{}

	for rows.Next() {
		var (
			target string
			ts     int64
		)

		if err := rows.Scan(&target, &ts); err != nil {
			return nil, err
		}

		last[target] = time.UnixMilli(ts)
	}

	return last, rows.Err()
}

// KeysUsed is when each key was last used, in unix ms.
func (s *Store) KeysUsed() (map[string]int64, error) {
	return s.latest(`SELECT key, key, MAX(ts) FROM requests GROUP BY key`)
}

// ModelsUsed is when each model was last asked for, or answered for another, in unix ms.
func (s *Store) ModelsUsed() (map[string]int64, error) {
	return s.latest(`SELECT model, served, MAX(ts) FROM requests GROUP BY model, served`)
}

// latest is the last time by each of two names a query's rows have.
func (s *Store) latest(query string) (map[string]int64, error) {
	rows, err := s.r.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	last := map[string]int64{}

	for rows.Next() {
		var (
			a, b string
			ts   int64
		)

		if err := rows.Scan(&a, &b, &ts); err != nil {
			return nil, err
		}

		last[a], last[b] = max(last[a], ts), max(last[b], ts)
	}

	return last, rows.Err()
}

// Spent is how many tokens a key has used since a time.
func (s *Store) Spent(key string, since time.Time) (n int, err error) {
	return n, s.r.QueryRow(`SELECT COALESCE(SUM(input + output + cache_read + cache_write), 0)
		FROM requests WHERE key = ? AND ts >= ?`, key, since.UnixMilli()).Scan(&n)
}

// Price gives what a model answered while it had no price the one it has now.
func (s *Store) Price(model string, p config.Price) error {
	_, err := s.w.Exec(`UPDATE requests
		SET cost = (input * ? + output * ? + cache_read * ? + cache_write * ?) / 1e6
		WHERE cost = 0 AND served = ?`,
		p.Input, p.Output, cmp.Or(p.CacheRead, p.Input), cmp.Or(p.CacheWrite, p.Input), model)

	return err
}

// Sum is the traffic of one group in one stretch of time.
type Sum struct {
	Group []string `json:"group"` // one value for each column grouped by
	T     int64    `json:"t"`     // where the stretch starts, unix ms; 0 when time is not cut up

	Requests   int     `json:"requests"`
	Errors     int     `json:"errors"`   // a client that went away is not one
	FellBack   int     `json:"fellBack"` // answered, but not by the target whose turn it was
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cacheRead"`
	CacheWrite int     `json:"cacheWrite"`
	Reasoning  int     `json:"reasoning"`
	Cost       float64 `json:"cost"`
	Uncosted   int     `json:"uncosted"` // used tokens, but had no price
	TTFT       float64 `json:"ttft"`     // mean ms, over the requests that were answered
	Duration   float64 `json:"duration"` // mean ms, over those that did not fail
	Speed      float64 `json:"speed"`    // output tokens a second, over the time spent on them
	Last       int64   `json:"last"`     // when the last of them came, unix ms
}

// Groups are the columns analytics can be grouped by.
var Groups = []string{"key", "model", "served", "credential", "api", "error", "client"}

// Analytics sums the rows a query picks, grouped by any of Groups and, with a bucket, by
// stretches of that length. There is no second store to keep in step: it is one query.
func (s *Store) Analytics(q Query, by []string, bucket time.Duration) ([]Sum, error) {
	for _, col := range by {
		if !slices.Contains(Groups, col) {
			return nil, fmt.Errorf("cannot group by %q", col)
		}
	}

	// Stretches are counted from the start of the window, so whoever asks decides where a
	// day begins.
	t := "0"
	if ms := bucket.Milliseconds(); ms > 0 {
		t = fmt.Sprintf("(ts - %[1]d) / %[2]d * %[2]d + %[1]d", q.From.UnixMilli(), ms)
	}

	cols := strings.Join(append([]string{"t"}, by...), ", ")
	where, args := q.where()

	rows, err := s.r.Query(`SELECT `+t+` AS `+cols+`, COUNT(*), SUM(`+outcomes["failed"]+`),
			SUM(`+outcomes["fellback"]+`), SUM(input), SUM(output), SUM(cache_read),
			SUM(cache_write), SUM(reasoning), SUM(cost),
			SUM(cost = 0 AND input + output + cache_read + cache_write > 0),
			COALESCE(AVG(NULLIF(ttft, 0)), 0), 
			COALESCE(AVG(CASE WHEN NOT (`+outcomes["failed"]+`) THEN duration END), 0),
			COALESCE(SUM(output) * 1000.0 / SUM(CASE WHEN output > 0 THEN `+took+` END), 0), MAX(ts)
		FROM requests WHERE `+where+`
		GROUP BY `+cols+` ORDER BY `+cols, args...)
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
			&sum.CacheRead, &sum.CacheWrite, &sum.Reasoning, &sum.Cost, &sum.Uncosted, &sum.TTFT,
			&sum.Duration, &sum.Speed, &sum.Last)

		if err := rows.Scan(into...); err != nil {
			return nil, err
		}

		out = append(out, sum)
	}

	return out, rows.Err()
}

// Point is the speed of one answer, for drawing how speeds are spread.
type Point struct {
	TS         int64   `json:"ts"`
	Key        string  `json:"key"`
	Model      string  `json:"model"`
	Served     string  `json:"served"`
	Credential string  `json:"credential"`
	Upstream   string  `json:"upstream"`
	Client     string  `json:"client"`
	Speed      float64 `json:"speed"` // output tokens a second
	TTFT       int64   `json:"ttft"`  // ms
}

// Speeds are the speeds of answers, or of one in so many of them.
type Speeds struct {
	Each   int     `json:"each"`
	Points []Point `json:"points"`
}

const drawn = 20_000 // points, about: more of them draw the same picture

// Speeds returns the speed of each answer a query picks that generated anything, oldest
// first. Of very many it takes one in so many, spread over all of them.
func (s *Store) Speeds(q Query) (*Speeds, error) {
	where, args := q.where()
	where += " AND output > 0"

	var n int
	if err := s.r.QueryRow(`SELECT COUNT(*) FROM requests WHERE `+where, args...).Scan(&n); err != nil {
		return nil, err
	}

	out := Speeds{Each: n/drawn + 1, Points: []Point{}}

	rows, err := s.r.Query(`SELECT ts, key, model, served, credential, upstream, client,
			output, ttft, duration, stream
		FROM requests WHERE `+where+` AND id % ? = 0 ORDER BY ts, id`, append(args, out.Each)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			p        Point
			output   int
			duration int64
			stream   bool
		)

		err := rows.Scan(&p.TS, &p.Key, &p.Model, &p.Served, &p.Credential, &p.Upstream,
			&p.Client, &output, &p.TTFT, &duration, &stream)
		if err != nil {
			return nil, err
		}

		p.Speed = speed(output, p.TTFT, duration, stream)
		out.Points = append(out.Points, p)
	}

	return &out, rows.Err()
}
