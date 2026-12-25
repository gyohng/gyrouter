package upstream

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

func TestTidy(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	byHand := t.TempDir()

	c := &config.Config{
		Credentials: []config.Credential{
			{ID: "one", Method: "acp"}, {ID: "hand", Method: "cli", Dir: byHand},
		},
		Gone: map[string]string{"gone": "Gone", "../..": "Elsewhere"},
	}

	put := func(path string, age time.Duration) string {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}

		os.WriteFile(path, nil, 0o600)
		os.Chtimes(path, time.Time{}, time.Now().Add(-age))

		return path
	}

	home, gone := filepath.Join(p.Dir, "cli", "one"), filepath.Join(p.Dir, "cli", "gone")

	stays := []string{
		put(filepath.Join(p.Dir, "config.json"), 9*time.Hour),
		put(filepath.Join(home, ".codex", "auth.json"), 9*time.Hour),
		put(filepath.Join(home, ".codex", "sessions", "new"), time.Minute),
		put(filepath.Join(byHand, ".codex", "sessions", "old"), 9*time.Hour),
		put(filepath.Join(byHand, ownDir, "config.json"), 9*time.Hour),
	}
	goes := []string{
		put(filepath.Join(home, ".codex", "sessions", "old"), 9*time.Hour),
		put(filepath.Join(home, ownDir, "123", "prompt.txt"), time.Minute),
		put(filepath.Join(gone, ".codex", "auth.json"), time.Minute),
	}

	p.Clear(c)
	p.Sweep(c)

	for _, path := range stays {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s is to stay: %v", path, err)
		}
	}

	for _, path := range goes {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s is still there", path)
		}
	}
}
