package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// File is the config on disk and its current snapshot in memory.
type File struct {
	// Saved, when set, is called after each change.
	Saved func()

	path string

	mu  sync.Mutex // serialises Update
	cur atomic.Pointer[Config]
}

// Open reads config.json from dir, or starts from the defaults when there is none yet.
func Open(dir string) (*File, error) {
	f := &File{path: filepath.Join(dir, "config.json")}
	cfg := defaults()

	data, err := os.ReadFile(f.path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	if err == nil {
		if err := json.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("%s: %w", f.path, err)
		}
	}

	if err := cfg.check(); err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}

	f.cur.Store(cfg)

	return f, nil
}

func defaults() *Config {
	return &Config{
		Settings: Settings{
			RequireKey: true,
			OptOut:     true,
			Tailscale:  Tailscale{Hostname: "gyrouter"},
			Log:        Log{Bodies: true, Days: 70, BodyRows: 2000},
		},
		Policies: []Policy{{
			ID:        DefaultPolicy,
			Name:      "Failover",
			Strategy:  "failover",
			Retries:   1,
			Backoff:   Duration(2 * time.Second),
			Probe:     Duration(5 * time.Minute),
			Wait:      Duration(30 * time.Second),
			FirstByte: Duration(2 * time.Minute),
			Idle:      Duration(5 * time.Minute),
		}},
	}
}

// Snapshot returns the current config. It is never modified; Update replaces it.
func (f *File) Snapshot() *Config { return f.cur.Load() }

// Update applies change to a copy of the config, validates the result, saves it and makes
// it current. Writers queue here; readers never wait.
func (f *File) Update(change func(*Config) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	data, err := json.Marshal(f.cur.Load())
	if err != nil {
		return err
	}

	next := new(Config)
	if err := json.Unmarshal(data, next); err != nil {
		return err
	}

	if err := change(next); err != nil {
		return err
	}

	if err := next.check(); err != nil {
		return err
	}

	data, err = json.Marshal(next, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return err
	}

	if err := writeAtomic(f.path, data); err != nil {
		return err
	}

	f.cur.Store(next)

	if f.Saved != nil {
		f.Saved()
	}

	return nil
}

// writeAtomic replaces path with data; a reader sees the old file or the new one, never a
// torn write. The file holds secrets, and CreateTemp makes it 0600.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly once the rename has happened

	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}

	cerr := tmp.Close()
	if err == nil {
		err = cerr
	}

	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	return os.Rename(tmp.Name(), path)
}
