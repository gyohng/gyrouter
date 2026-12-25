package upstream

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
)

// Whether Google may use what an account sends to agy is Enable Telemetry in its /config. The
// answer is kept with the account, and agy takes it only at a terminal: there, or in the setup it
// opens with where it was never used before.

// agySteps are the keys that lead from each screen of agy's to that setting read as off, the first
// that matches first. What agrees to the use of data is only passed with its box empty.
var agySteps = []struct {
	screen *regexp.Regexp
	keys   []string // none: it is off
}{
	{regexp.MustCompile(`(?m)^> Enable Telemetry +off`), nil},
	{regexp.MustCompile(`(?m)^> Enable Telemetry +on`), []string{"Enter"}},
	{regexp.MustCompile(`(?m)^ +Enable Telemetry *\n +> on`), []string{"Down"}},
	{regexp.MustCompile(`(?m)^ +Enable Telemetry *\n +on.*\n +> off`), []string{"Enter"}},
	{regexp.MustCompile(`(?m)^ +Search: *$`), []string{"-l", "Enable Telemetry"}},
	{regexp.MustCompile(`(?m)^> /config +Open`), []string{"Enter"}},

	{regexp.MustCompile(`Choose your color scheme`), []string{"Enter"}},
	{regexp.MustCompile(`> \[[^ ]\] Yes, I agree`), []string{"Enter"}},
	{regexp.MustCompile(`> \[ \] Yes, I agree`), []string{"Down"}},
	{regexp.MustCompile(`(?s)\[ \] Yes, I agree.*> +Previous`), []string{"Right"}},
	{regexp.MustCompile(`(?s)\[ \] Yes, I agree.*> +Done`), []string{"Enter"}},
	{regexp.MustCompile(`Do you trust the contents`), []string{"Enter"}},

	{regexp.MustCompile(`(?m)^\? for shortcuts`), []string{"-l", "/config"}},
}

// patience is how long agy may take to get to it: a few seconds is usual.
var patience = 30 * time.Second

var errSignedOut = errors.New("it is not signed in")

// silence sees to it that agy's telemetry is off in the account a credential is signed in to, and
// fails where it cannot. It looks once, and again after a sign-in or an edit.
func (p *Local) silence(cr *config.Credential) error {
	p.mu.Lock()
	isSilent := p.silent[cr.ID] == p.launch(cr)
	p.mu.Unlock()

	if isSilent || !p.optsOut() || nameOf(cr) != "agy" {
		return nil
	}

	err := p.switchOff(cr)
	if err == errSignedOut {
		return nil // which its agent says better, and there is no account to look at yet
	}

	if err != nil {
		return fmt.Errorf("%s is not used, as gyrouter opts out of telemetry and could not see "+
			"Enable Telemetry off in agy's /config: %w", cr.Name, err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.silent == nil {
		p.silent = map[string]string{}
	}

	p.silent[cr.ID] = p.launch(cr)

	return nil
}

func (p *Local) switchOff(cr *config.Credential) error {
	scratch, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	// agy asks whether it may work in a directory, and remembers each: so it is always this one.
	dir := filepath.Join(p.Home(cr), ownDir, "agy")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	shown := *cr
	shown.Method = "tmux"

	t, err := p.terminal(&shown, dir, p.Env(cr, scratch), []string{Program(cr)})
	if err != nil {
		return err
	}
	defer t.close()

	var last string

	for until := time.Now().Add(patience); time.Now().Before(until); {
		time.Sleep(300 * time.Millisecond)

		screen, err := t.run("", "capture-pane", "-p", "-t", t.session)
		if err != nil {
			return err
		}

		if strings.Contains(screen, "Select login method") {
			return errSignedOut
		}

		if screen != last { // it may still be drawing
			last = screen
			continue
		}

		for _, step := range agySteps {
			if !step.screen.MatchString(screen) {
				continue
			}

			if step.keys == nil {
				return nil
			}

			keys := append([]string{"send-keys", "-t", t.session}, step.keys...)
			if _, err := t.run("", keys...); err != nil {
				return err
			}

			break
		}
	}

	return fmt.Errorf("it stopped at %q", lastWords(last))
}
