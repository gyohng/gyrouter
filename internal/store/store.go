// Package store keeps what grows: the log of requests, the chats of the admin, what the router
// has learned about its upstreams, what it is leaving alone, and the limits it was told of.
// Everything else lives in the config file.
package store

import (
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gyohng/gyrouter/internal/quirk"
	"github.com/gyohng/gyrouter/internal/quota"
	"github.com/gyohng/gyrouter/internal/route"
)

const schema = `
CREATE TABLE IF NOT EXISTS requests (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  ts          INTEGER NOT NULL,
  key         TEXT NOT NULL,
  model       TEXT NOT NULL,
  served      TEXT NOT NULL,
  credential  TEXT NOT NULL,
  upstream    TEXT NOT NULL,
  api         TEXT NOT NULL,
  stream      INTEGER NOT NULL,
  status      INTEGER NOT NULL,
  error       TEXT NOT NULL,
  attempts    INTEGER NOT NULL,
  trace       TEXT NOT NULL,
  ttft        INTEGER NOT NULL,
  duration    INTEGER NOT NULL,
  input       INTEGER NOT NULL,
  output      INTEGER NOT NULL,
  cache_read  INTEGER NOT NULL,
  cache_write INTEGER NOT NULL,
  reasoning   INTEGER NOT NULL,
  cost        REAL NOT NULL,
  client      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS requests_ts ON requests (ts);
CREATE INDEX IF NOT EXISTS requests_key ON requests (key, ts);

CREATE TABLE IF NOT EXISTS bodies (
  id INTEGER PRIMARY KEY, request BLOB, sent BLOB, received BLOB, response BLOB
);

CREATE TABLE IF NOT EXISTS chats (
  id      TEXT PRIMARY KEY,
  title   TEXT NOT NULL,
  model   TEXT NOT NULL,
  effort  TEXT NOT NULL,
  updated INTEGER NOT NULL,
  turns   TEXT NOT NULL,
  system  TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS learned (target TEXT PRIMARY KEY, fixes TEXT NOT NULL);

CREATE TABLE IF NOT EXISTS cooling (key TEXT PRIMARY KEY, state TEXT NOT NULL);

CREATE TABLE IF NOT EXISTS stated (source TEXT PRIMARY KEY, reading TEXT NOT NULL);
`

type Store struct {
	w, r    *sql.DB // one connection does all the writing; reading goes on beside it
	log     *slog.Logger
	written func([]Request)

	queue   chan Request
	stop    chan struct{}
	done    chan struct{}
	dropped atomic.Int64
}

// Open opens gyrouter.db in dir, making it if it is not there, and starts writing what
// Add is given. written, when not nil, is told of the rows once they are in the log.
func Open(dir string, log *slog.Logger, written func([]Request)) (*Store, error) {
	path, err := filepath.Abs(filepath.Join(dir, "gyrouter.db"))
	if err != nil {
		return nil, err
	}

	// Prompts are in there: the file is the owner's alone, and SQLite gives the files it
	// keeps beside the database the same mode.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()

	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=busy_timeout(5000)"}).String()

	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	w.SetMaxOpenConns(1)

	if _, err := w.Exec(schema); err != nil {
		w.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	// A database from before these columns gets them; one that has them refuses them.
	for _, added := range []string{"requests ADD COLUMN client", "chats ADD COLUMN system"} {
		_, err = w.Exec(`ALTER TABLE ` + added + ` TEXT NOT NULL DEFAULT ''`)
		if err != nil && !strings.Contains(err.Error(), "duplicate column") {
			w.Close()
			return nil, fmt.Errorf("open %s: %w", path, err)
		}
	}

	r, err := sql.Open("sqlite", dsn)
	if err != nil {
		w.Close()
		return nil, err
	}

	s := &Store{
		w: w, r: r, log: log, written: written,
		queue: make(chan Request, 4096), stop: make(chan struct{}), done: make(chan struct{}),
	}

	go s.write()

	return s, nil
}

// Close writes what is still queued and closes the database.
func (s *Store) Close() error {
	close(s.stop)
	<-s.done

	return errors.Join(s.w.Close(), s.r.Close())
}

// Add queues a finished request for the log. It never waits: logging must not slow a
// request, so a row that finds the queue full is dropped and counted.
func (s *Store) Add(r Request) {
	r.Speed = speed(r.Output, r.TTFT, r.Duration, r.Stream)

	select {
	case s.queue <- r:
	default:
		s.dropped.Add(1)
	}
}

// write drains the queue, a few hundred rows to a transaction or whatever came in the
// last quarter of a second.
func (s *Store) write() {
	defer close(s.done)

	batch := make([]Request, 0, 256)

	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()

	for {
		select {
		case r := <-s.queue:
			batch = append(batch, r)
			if len(batch) < cap(batch) {
				continue
			}

		case <-tick.C:

		case <-s.stop:
			for len(s.queue) > 0 {
				batch = append(batch, <-s.queue)
			}

			s.flush(batch)

			return
		}

		s.flush(batch)
		batch = batch[:0]
	}
}

func (s *Store) flush(batch []Request) {
	if n := s.dropped.Swap(0); n > 0 {
		s.log.Warn("the log could not keep up", "dropped", n)
	}

	if len(batch) == 0 {
		return
	}

	// Outside the transaction: an image takes a moment to cut out of a body.
	for _, r := range batch {
		if b := r.Bodies; b != nil {
			b.Request, b.Sent = tidy(b.Request), tidy(b.Sent)
			b.Received, b.Response = withoutMedia(b.Received), withoutMedia(b.Response)
		}
	}

	err := s.insert(batch)
	if err != nil {
		s.log.Error("the log was not written", "rows", len(batch), "err", err)
		return
	}

	if s.written != nil {
		s.written(batch)
	}
}

func (s *Store) insert(batch []Request) error {
	tx, err := s.w.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for i := range batch {
		r := &batch[i]

		res, err := tx.Exec(insertRequest, r.fields()...)
		if err != nil {
			return err
		}

		r.ID, _ = res.LastInsertId()

		if b := r.Bodies; b != nil {
			_, err := tx.Exec(`INSERT INTO bodies VALUES (?, ?, ?, ?, ?)`,
				r.ID, b.Request, b.Sent, b.Received, b.Response)
			if err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

// Sweep deletes the requests older than so many days, with their bodies, and keeps bodies
// for no more than the newest few. Zero keeps them all, and so does the -1 some write for it.
func (s *Store) Sweep(days, bodyRows int) error {
	before := time.Now().AddDate(0, 0, -days).UnixMilli()
	if days <= 0 {
		before = 0
	}

	if bodyRows <= 0 {
		bodyRows = math.MaxInt32
	}

	_, err := s.w.Exec(`DELETE FROM requests WHERE ts < ?`, before)
	if err != nil {
		return err
	}

	_, err = s.w.Exec(`DELETE FROM bodies WHERE id NOT IN (SELECT id FROM requests)
		OR id <= (SELECT id FROM bodies ORDER BY id DESC LIMIT 1 OFFSET ?)`, bodyRows)
	if err != nil {
		return err
	}

	return s.shrink()
}

// shrink gives the disk back what was deleted, once that is most of the file: SQLite keeps it to
// be written over.
func (s *Store) shrink() error {
	var free, all int
	err := s.w.QueryRow(`SELECT * FROM pragma_freelist_count, pragma_page_count`).Scan(&free, &all)
	if err != nil || free*2 < all {
		return err
	}

	// The whole of what stays is copied aside, which is not to be done in memory.
	_, err = s.w.Exec(`PRAGMA temp_store = FILE; VACUUM; PRAGMA wal_checkpoint(TRUNCATE)`)
	_, _ = s.w.Exec(`PRAGMA temp_store = MEMORY`)

	return err
}

// Learned is everything the upstreams have taught, by target:
// "<credential id>/<upstream model>/<dialect>".
func (s *Store) Learned() (map[string]quirk.Learned, error) {
	return kept[quirk.Learned](s.r, `SELECT target, fixes FROM learned`)
}

func (s *Store) Learn(target string, l quirk.Learned) error {
	fixes, err := json.Marshal(l)
	if err != nil {
		return err
	}

	_, err = s.w.Exec(`INSERT INTO learned VALUES (?1, CAST(?2 AS TEXT))
		ON CONFLICT (target) DO UPDATE SET fixes = excluded.fixes`, target, fixes)

	return err
}

func (s *Store) Forget(target string) error {
	_, err := s.w.Exec(`DELETE FROM learned WHERE target = ?`, target)

	return err
}

// Cooling is what the router was leaving alone when it last said.
func (s *Store) Cooling() ([]route.Cooling, error) {
	all, err := kept[route.Cooling](s.r, `SELECT key, state FROM cooling`)

	return slices.Collect(maps.Values(all)), err
}

// Cool keeps what the router is leaving alone, so that a restart does not forget an
// account that is out of quota.
func (s *Store) Cool(all []route.Cooling) error {
	byKey := map[string]route.Cooling{}
	for _, c := range all {
		byKey[c.Key] = c
	}

	return replace(s.w, "cooling", byKey)
}

// Stated is what the upstreams' answers had said of their limits when gyrouter stopped.
func (s *Store) Stated() (map[string]quota.Reading, error) {
	return kept[quota.Reading](s.r, `SELECT source, reading FROM stated`)
}

func (s *Store) State(all map[string]quota.Reading) error {
	return replace(s.w, "stated", all)
}

// kept reads a table of keys and what is kept as JSON under each.
func kept[T any](db *sql.DB, query string) (map[string]T, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	all := map[string]T{}

	for rows.Next() {
		var (
			key  string
			text []byte
			v    T
		)

		if err := rows.Scan(&key, &text); err != nil {
			return nil, err
		}

		if err := json.Unmarshal(text, &v); err != nil {
			return nil, fmt.Errorf("what is kept of %s: %w", key, err)
		}

		all[key] = v
	}

	return all, rows.Err()
}

// replace writes such a table anew.
func replace[T any](db *sql.DB, table string, all map[string]T) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM ` + table); err != nil {
		return err
	}

	for key, v := range all {
		text, err := json.Marshal(v)
		if err != nil {
			return err
		}

		_, err = tx.Exec(`INSERT INTO `+table+` VALUES (?1, CAST(?2 AS TEXT))`, key, text)
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}
