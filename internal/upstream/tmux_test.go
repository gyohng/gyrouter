package upstream

import (
	"os"
	"os/exec"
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
			`{"model":"m","messages":[{"role":"user","content":"Read main.go."}]}`,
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
}
