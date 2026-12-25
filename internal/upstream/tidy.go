package upstream

import (
	"os"
	"path/filepath"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// left is where the CLIs keep the conversations they have had and logs of them, in a home. Each
// request is a conversation of its own, so nobody ever goes on with one.
var left = []string{
	".claude/projects", ".claude/debug", ".claude/todos", ".claude/shell-snapshots",
	".codex/sessions", ".codex/log", ".codex/shell_snapshots", ".codex/.tmp",
	".gemini/antigravity-cli/conversations", ".gemini/antigravity-cli/implicit",
	".gemini/antigravity-cli/brain", ".gemini/antigravity-cli/presence",
	".gemini/antigravity-cli/annotations", ".gemini/antigravity-cli/crashes",
	".gemini/antigravity-cli/log",
	".grok/sessions", ".grok/logs",
	".local/share/opencode/log",
}

// Clear removes what no process can be using as gyrouter starts: the directories an earlier one
// that was killed ran its processes in, and the homes of credentials deleted since, logins and
// all. A home that was given by hand is left alone.
func (p *Local) Clear(c *config.Config) {
	os.RemoveAll(filepath.Join(p.Dir, "tmux"))

	for _, cr := range c.Credentials {
		if cr.Method != "http" && cr.Dir == "" {
			os.RemoveAll(filepath.Join(p.Home(&cr), ownDir))
		}
	}

	homes, _ := os.ReadDir(filepath.Join(p.Dir, "cli"))
	for _, home := range homes {
		id := home.Name()
		if _, isGone := c.Gone[id]; isGone && c.Credential(id) == nil {
			os.RemoveAll(filepath.Join(p.Dir, "cli", id))
		}
	}
}

// Sweep removes the conversations the CLIs have kept, once they are an hour old. In a home that
// was given by hand they may be somebody's own, and stay.
func (p *Local) Sweep(c *config.Config) {
	for _, cr := range c.Credentials {
		if cr.Method != "cli" && cr.Method != "acp" || cr.Dir != "" {
			continue
		}

		for _, dir := range left {
			at := filepath.Join(p.Home(&cr), dir)

			kept, _ := os.ReadDir(at)
			for _, e := range kept {
				info, err := e.Info()
				if err == nil && time.Since(info.ModTime()) > time.Hour {
					os.RemoveAll(filepath.Join(at, e.Name()))
				}
			}
		}
	}
}
