package upstream

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// TestSandbox runs a script in each sandbox this machine has and looks at what it could
// reach: its own home and the system, but neither gyrouter's data nor another account.
func TestSandbox(t *testing.T) {
	const look = `cat > /dev/null
echo mine > "$HOME/kept" && echo "its home is writable"
cat "$DATA/config.json" 2>/dev/null || echo "no config"
cat "$DATA/cli/other/login" 2>/dev/null || echo "no other account"
touch /usr/gy-probe 2>/dev/null || echo "the system is read-only"
test -x /bin/sh && echo "the system is there"`

	const want = "its home is writable\nno config\nno other account\n" +
		"the system is read-only\nthe system is there\n"

	for _, mode := range []string{"bwrap", "landlock", "seatbelt"} {
		t.Run(mode, func(t *testing.T) {
			p := &Local{Dir: t.TempDir()}
			cr := &config.Credential{ID: "c1", Method: "script", Sandbox: mode, Command: look}
			cr.Env = "DATA=" + p.Dir

			other := filepath.Join(p.Dir, "cli", "other")
			if err := os.MkdirAll(other, 0o700); err != nil {
				t.Fatal(err)
			}

			os.WriteFile(filepath.Join(other, "login"), []byte("a login\n"), 0o600)
			os.WriteFile(filepath.Join(p.Dir, "config.json"), []byte("the config\n"), 0o600)
			os.MkdirAll(p.Home(cr), 0o700)

			p.Check(t.Context())
			if !slices.Contains(p.Sandboxes, mode) {
				if err := p.Run(t.Context(), cr, Ask{Request: parse(t, hello)}, func(dialect.Event) {}); err == nil {
					t.Error("it runs without the sandbox it is to have")
				}
				t.Skip(mode + " does not work on this machine")
			}

			var said strings.Builder

			a := Ask{Request: parse(t, hello), Told: &strings.Builder{}, Heard: &said}
			if err := p.Run(t.Context(), cr, a, func(dialect.Event) {}); err != nil {
				t.Fatal(err)
			}

			if said.String() != want {
				t.Errorf("it said\n%s\nwant\n%s", said.String(), want)
			}
		})
	}
}

// On Linux a sandbox hides the operator's home, and so the CLIs installed there.
func TestHiddenProgram(t *testing.T) {
	own := t.TempDir()
	t.Setenv("HOME", own)
	t.Setenv("PATH", filepath.Join(own, "bin"))

	put := func(dir string) string {
		bin := filepath.Join(dir, "bin", "claude")
		os.MkdirAll(filepath.Dir(bin), 0o755)
		if err := os.WriteFile(bin, nil, 0o755); err != nil {
			t.Fatal(err)
		}

		return bin
	}
	theirs := put(own)

	p := &Local{Dir: t.TempDir(), Sandbox: "landlock"}
	cr := &config.Credential{ID: "c1", Command: "claude"}

	if p.IsInstalled(cr) {
		t.Error("one in the operator's home counts, where the sandbox hides it")
	}

	cr.Sandbox = "none"
	if got, err := p.find(cr, "claude"); got != theirs || err != nil {
		t.Errorf("without a sandbox: %s, %v", got, err)
	}

	cr.Sandbox = ""
	put(filepath.Join(p.Home(cr), ".local"))

	if !p.IsInstalled(cr) {
		t.Error("its own does not count")
	}
}

// npm is a link out of a directory of the PATH, and it is a shell that starts it.
func TestPrograms(t *testing.T) {
	node := real(t.TempDir())
	bin, lib := filepath.Join(node, "bin"), filepath.Join(node, "lib", "node_modules")

	if got := programs("/bin/sh", []string{"PATH=" + bin}); !slices.Contains(got, lib) {
		t.Errorf("%s is not left to read: %v", lib, got)
	}
}

// Whatever its sandbox, a process on a Mac is refused the keychain, and at once: were it let
// through, macOS would ask at the screen for one to use.
func TestNoKeychain(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has one")
	}

	p := &Local{Dir: t.TempDir()}
	p.Check(t.Context())

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	for _, mode := range []string{"none", "seatbelt"} {
		cr := &config.Credential{ID: "c1", Method: "cli", Sandbox: mode, Command: "security"}

		_, err := p.Output(ctx, cr, "security", "add-generic-password", "-a", "gy", "-s", "gy", "-w", "x")
		if err == nil || ctx.Err() != nil || !strings.Contains(err.Error(), "authorization") {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestAroundData(t *testing.T) {
	home := t.TempDir()

	for _, mode := range []string{"landlock", "seatbelt"} {
		p := &Local{Dir: filepath.Join(home, "gyrouter"), Sandboxes: []string{mode}}
		cr := &config.Credential{Name: "codex", Sandbox: mode, Dir: home}
		os.MkdirAll(p.Dir, 0o700)

		if _, err := p.confined(cr, home, []string{"/bin/sh"}); err == nil {
			t.Errorf("%s takes a home that holds gyrouter's data for a confined one", mode)
		}
	}
}

func TestNested(t *testing.T) {
	p := &Local{Dir: t.TempDir()}
	cr := &config.Credential{ID: "c1", Sandbox: "docker", Image: "cli:1", Env: "TOKEN_FILE=t"}
	home := p.Home(cr)

	got := strings.Join(p.nested(cr, home, []string{"claude", "-p"}, false), " ")

	for _, want := range []string{
		"docker run --rm --init -i -v " + home + ":" + home + " -w " + home + " ",
		" -e HOME=" + home + " ",
		" -e TOKEN_FILE=t ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%s\nlacks %q", got, want)
		}
	}

	if strings.Contains(got, "-e PATH=") || !strings.HasSuffix(got, ` "$@" claude -p`) {
		t.Errorf("the image's own PATH, then the image and the command: %s", got)
	}

	if bin, err := exec.LookPath("docker"); err == nil && !strings.HasPrefix(got, bin+" run ") {
		t.Errorf("docker is not this machine's own, as tmux would need: %s", got)
	}

	if got := strings.Join(p.nested(cr, home, nil, true), " "); !strings.Contains(got, " -t ") {
		t.Errorf("a program that is shown has no terminal: %s", got)
	}

	cr.Env += "\nPATH={dir}/bin:/usr/bin"
	got = strings.Join(p.nested(cr, home, []string{"claude"}, false), " ")
	if strings.Count(got, "-e PATH=") != 1 || !strings.Contains(got, "-e PATH="+home+"/bin:/usr/bin ") {
		t.Errorf("a PATH the credential sets goes in: %s", got)
	}
}
