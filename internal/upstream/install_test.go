package upstream

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
)

// An npm that installs version 2.0 of whatever it is asked for, as claude.
const npm = `#!/bin/sh
case $1 in
view) echo 2.0 ;;
install) mkdir -p "$NPM_CONFIG_PREFIX/bin" && cd "$NPM_CONFIG_PREFIX/bin" &&
	printf '#!/bin/sh\necho "2.0 (Claude Code)"\n' > claude && chmod +x claude ;;
esac`

func TestInstall(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")

	p := &Local{Dir: t.TempDir()}
	p.Check(t.Context())
	one := &config.Credential{ID: "one", Name: "One", Method: "cli", Command: "claude --verbose"}
	two := &config.Credential{ID: "two", Name: "Two", Method: "cli", Command: "claude"}

	for _, cr := range []*config.Credential{one, two} {
		bin := filepath.Join(p.Home(cr), ".local", "bin")
		if err := os.MkdirAll(bin, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(bin, "npm"), []byte(npm), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if got, want := p.Version(t.Context(), one), (Version{Latest: "2.0"}); got != want {
		t.Errorf("before: %+v, want %+v", got, want)
	}

	if err := p.Update(t.Context(), one); err != nil {
		t.Fatal(err)
	}

	want := Version{Installed: "2.0", Latest: "2.0", IsOwn: true}
	if got := p.Version(t.Context(), one); got != want {
		t.Errorf("after: %+v, want %+v", got, want)
	}

	if !p.IsInstalled(one) || p.IsInstalled(two) {
		t.Error("what one credential installed is not its own alone")
	}

	if got := Installer(&config.Credential{Command: "/opt/claude"}); got != "" {
		t.Errorf("one given by its path would be installed by %s", got)
	}
}
