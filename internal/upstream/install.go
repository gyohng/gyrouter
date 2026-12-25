package upstream

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
)

// packages are the CLIs that come from npm, by the name of their program.
var packages = map[string]string{
	"claude":   "@anthropic-ai/claude-code",
	"codex":    "@openai/codex",
	"grok":     "@xai-official/grok",
	"opencode": "@opencode/cli",
}

// Program is the name of what a credential runs, or its path.
func Program(cr *config.Credential) string {
	name, _, _ := strings.Cut(strings.TrimSpace(cr.Command), " ")
	return name
}

// Installer is the command that puts the latest version of a credential's CLI into its home.
// There is none for a program gyrouter does not know, or one given by its path.
func Installer(cr *config.Credential) string {
	name := Program(cr)

	switch {
	case packages[name] != "":
		return "npm install -g " + packages[name] + "@latest"
	case name == "agy":
		return `bash -o pipefail -c 'curl -fsSL https://antigravity.google/cli/install.sh | ` +
			`bash -s -- --dir "$HOME/.local/bin"'`
	}

	return ""
}

// IsInstalled tells whether a credential's program is on the PATH its process will have. What an
// image has is not known without starting it.
func (p *Local) IsInstalled(cr *config.Credential) bool {
	if cr.Sandbox == "docker" {
		return p.isOwn(cr)
	}

	_, err := p.find(cr, Program(cr))
	return err == nil
}

// isOwn tells whether it is installed in the credential's home.
func (p *Local) isOwn(cr *config.Credential) bool {
	_, err := os.Lstat(filepath.Join(p.Home(cr), ".local", "bin", Program(cr)))
	return err == nil
}

// Version is which version of its CLI a credential runs.
type Version struct {
	Installed string `json:"installed"`       // empty when it is not
	Latest    string `json:"latest,omitzero"` // where npm can tell
	IsOwn     bool   `json:"isOwn"`           // in the credential's home, and not the machine's or the image's
}

var numbered = regexp.MustCompile(`\d+\.\d+[-+.\w]*`)

// Version asks the CLI itself, and npm for the latest.
func (p *Local) Version(ctx context.Context, cr *config.Credential) Version {
	latest := make(chan string, 1)

	go func() {
		var out []byte
		if pkg := packages[Program(cr)]; pkg != "" {
			out, _ = p.Output(ctx, cr, "npm", "view", pkg, "version")
		}
		latest <- strings.TrimSpace(string(out))
	}()

	out, err := p.Output(ctx, cr, Program(cr), "--version")
	v := Version{Latest: <-latest, IsOwn: p.isOwn(cr)}

	if err == nil {
		v.Installed = cmp.Or(numbered.FindString(string(out)), "of no stated version")
	}

	return v
}

// Update installs the latest version of a credential's CLI in its home.
func (p *Local) Update(ctx context.Context, cr *config.Credential) error {
	_, err := p.Output(ctx, cr, "sh", "-c", Installer(cr))
	p.LetGo(cr.ID) // a running agent is still the old one

	return err
}
