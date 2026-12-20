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
		ID: "c1", Method: "tmux", Command: os.Args[0], Ready: `ready>$`, Env: "GY_FAKE=repl",
	}

	got, err := asked(t, p, cr, hello, "")
	if err != nil {
		t.Fatal(err)
	}

	if want := "start\ntext \"Hello from the terminal.\"\nstop end\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
