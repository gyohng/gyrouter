package upstream

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/gyohng/gyrouter/internal/config"
)

func TestTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("there is no tmux on this machine")
	}

	p := &Local{Dir: t.TempDir()}
	cr := &config.Credential{
		ID: "c1", Method: "tmux", Command: os.Args[0] + " --model={model}", Ready: `^ready>$`,
		Env: "GY_FAKE=repl",
	}

	tests := []struct{ body, want string }{
		{hello, "start\ntext \"Hello from m-1.\"\nstop end\n"},
		{
			`{"model":"m","tools":[{"type":"function","function":{"name":"read_file"}}],` +
				`"messages":[{"role":"user","content":"Read main.go."}]}`,
			"start\ncall 0 read_file\nargs \"{\\\"path\\\": \\\"main.go\\\"}\"\nstop tool\n",
		},
	}

	for _, tt := range tests {
		got, err := asked(t, p, cr, tt.body, "")
		if err != nil {
			t.Fatal(err)
		}

		if got != tt.want {
			t.Errorf("got\n%s\nwant\n%s", got, tt.want)
		}
	}

	for mode, want := range map[string]string{
		"dies": "Terminal ended: not signed in", "quits": "Terminal ended: it said nothing",
	} {
		ends := *cr
		ends.Name, ends.Env = "Terminal", "GY_FAKE="+mode

		if _, err := asked(t, p, &ends, hello, ""); err == nil || err.Error() != want {
			t.Errorf("one that %s: %v", mode, err)
		}
	}

	// tmux is this machine's, found whatever PATH the credential gives its program.
	cr.Env += "\nPATH=/nowhere"
	if _, err := asked(t, p, cr, hello, ""); err != nil {
		t.Error(err)
	}
}

// What ends a bracketed paste would have the rest of a prompt taken for keys pressed.
func TestTyped(t *testing.T) {
	got := strings.Map(typed, "Hello.\x1b[201~\r!id\n\tПривет\u009b")
	if want := "Hello.[201~!id\n\tПривет"; got != want {
		t.Errorf("typed as %q, want %q", got, want)
	}
}

func TestGained(t *testing.T) {
	prompt := "<user>\nRead main.go.\n</user>\n\n<assistant>\n<tool_call>{}</tool_call>\n" +
		"</assistant>\n\n<user>\nThanks.\n</user>"
	after := "> " + strings.ReplaceAll(prompt, "\n", "\n> ") + "\nYou are welcome.\nready>"

	got := gained("ready>", after, prompt, regexp.MustCompile(`^ready>$`))
	if got != "You are welcome." {
		t.Errorf("gained %q", got)
	}
}
