package upstream

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// fakeAgy shows the screens of an agy never used before, in an account whose telemetry is on, and
// writes down whether it is each time that is saved.
func fakeAgy(mode string) {
	raw := exec.Command("stty", "raw", "-echo")
	raw.Stdin = os.Stdin
	raw.Run()

	const box = "Yes, I agree to help improve Antigravity CLI by allowing"

	screens := map[string]string{
		"colors":   "Choose your color scheme:\n  > terminal\n    light",
		"ticked":   "  > [x] " + box + "\n    [Previous]      [Done]",
		"unticked": "  > [ ] " + box + "\n    [Previous]      [Done]",
		"previous": "    [ ] " + box + "\n  >  Previous       [Done]",
		"done":     "    [ ] " + box + "\n    [Previous]    >  Done",
		"trust":    "Do you trust the contents of this project?\n> Yes, I trust this folder",
		"idle":     ">\n? for shortcuts",
		"typed":    "> /config\n> /config  Open settings panel\nesc to cancel",
		"settings": "Settings\n  Search:\n> Agent Mode     auto\n  Enable Telemetry             on",
		"on":       "Settings\n  Search: Enable Telemetry\n> Enable Telemetry on",
		"list":     "Settings\n  Enable Telemetry\n  > on (current)\n    off",
		"list off": "Settings\n  Enable Telemetry\n    on (current)\n  > off",
		"off":      "Settings\n  Search: Enable Telemetry\n> Enable Telemetry off",
	}

	const enter, down, right = "\r", "\x1b[B", "\x1b[C"

	next := map[string]string{
		"colors" + enter: "ticked", "ticked" + enter: "unticked", "unticked" + down: "previous",
		"previous" + right: "done", "done" + enter: "trust", "trust" + enter: "idle",
		"idle/config": "typed", "typed" + enter: "settings", "settingsEnable Telemetry": "on",
		"on" + enter: "list", "list" + down: "list off", "list off" + enter: "off",
	}
	at, typed := "colors", ""

	if mode == "agy-stuck" {
		at, next["list off"+enter] = "on", "on"
	}

	for keys := make([]byte, 64); ; {
		fmt.Print("\x1b[2J\x1b[H", strings.ReplaceAll(screens[at], "\n", "\r\n"))

		n, err := os.Stdin.Read(keys)
		if err != nil {
			return
		}

		typed += strings.Replace(string(keys[:n]), "\x1bO", "\x1b[", 1)

		if to := next[at+typed]; to != "" {
			at, typed = to, ""
			os.WriteFile(os.Getenv("HOME")+"/telemetry", []byte(at), 0o600)
		}
	}
}

// Only as an agent can agy be kept from reporting on its use, and only at a terminal from having
// the account's prompts used.
func TestAgyOptedOut(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("there is no tmux on this machine")
	}

	p := &Local{Dir: t.TempDir()}
	t.Cleanup(p.Stop)

	cr := &config.Credential{ID: "c1", Name: "Agy", Method: "cli", Driver: "agy",
		Command: os.Args[0], Env: "GY_FAKE=agy"}

	got, err := asked(t, p, cr, hello, "")
	if err != nil || !strings.Contains(got, "Hello from s1") {
		t.Errorf("got %q, %v; want the agent's answer", got, err)
	}

	telemetry := filepath.Join(p.Home(cr), "telemetry")
	if left, _ := os.ReadFile(telemetry); string(left) != "off" {
		t.Errorf("agy was left at %q", left)
	}

	// It is not looked at again until it may have changed.
	os.Remove(telemetry)

	models, err := p.Models(t.Context(), cr)
	if err != nil || len(models) != 1 || models[0].ID != "m-1" || len(models[0].Efforts) == 0 {
		t.Errorf("models = %+v, %v; want the agent's, with agy's efforts", models, err)
	}

	if _, err := os.Stat(telemetry); err == nil {
		t.Error("agy's settings were opened twice")
	}
}

func TestAgyStaysOn(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("there is no tmux on this machine")
	}

	was := patience
	patience = 4 * time.Second
	defer func() { patience = was }()

	p := &Local{Dir: t.TempDir()}
	cr := &config.Credential{ID: "c1", Name: "Agy", Method: "cli", Driver: "agy",
		Command: os.Args[0], Env: "GY_FAKE=agy-stuck"}

	_, err := asked(t, p, cr, hello, "")
	if err == nil || !strings.Contains(err.Error(), "could not see Enable Telemetry off") {
		t.Errorf("err = %v; want it refused", err)
	}
}
