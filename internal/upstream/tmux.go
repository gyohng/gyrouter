package upstream

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// tmux asks a program that has only a terminal interface: the last resort. Every request
// gets a session of its own — a reused one would show this client the last one's
// conversation. The prompt is pasted in, and the answer is what the screen gained by the
// time the idle prompt is back. Nothing streams.
func (p *Local) tmux(
	ctx context.Context, cr *config.Credential, a Ask, emit func(dialect.Event),
) error {
	f := flatten(a.Request, cr.Tools, false)
	if _, err := f.shown("a terminal", false, false); err != nil {
		return err
	}

	if err := p.silence(cr); err != nil {
		return err
	}

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	ready := regexp.MustCompile(cr.Ready)

	// It is started on the model asked for where its command names one: claude --model {model}.
	argv := strings.Fields(strings.ReplaceAll(cr.Command, "{model}", a.Model))
	if p.optsOut() && filepath.Base(argv[0]) == "codex" {
		argv = append(argv, codexUnwatched...)
	}

	t, err := p.terminal(cr, dir, p.Env(cr, dir), argv)
	if err != nil {
		return err
	}
	defer t.close()

	// settled waits until the screen shows the idle prompt and has stopped changing. One that
	// stands still for the patience given, if any, is not going to; a blank one is yet to begin.
	settled := func(patience time.Duration) (string, error) {
		last, since := "", time.Now()

		for {
			shown, err := t.run("", "display-message", "-p", "-t", t.session, "#{pane_dead}", ";",
				"capture-pane", "-p", "-J", "-S", "-", "-t", t.session)
			if err != nil {
				return "", err
			}

			dead, screen, _ := strings.Cut(shown, "\n")
			screen = strings.TrimRight(screen, "\n ")
			bottom := screen[strings.LastIndexByte(screen, '\n')+1:]

			switch {
			case dead == "1":
				return "", fmt.Errorf("%s ended: %s", cr.Name, lastWords(screen))
			case screen != last:
				last, since = screen, time.Now()
			case ready.MatchString(bottom):
				return screen, nil
			case patience > 0 && screen != "" && time.Since(since) > patience:
				return "", fmt.Errorf("%s's screen ends in %q, which the idle prompt %s does not match",
					cr.Name, bottom, cr.Ready)
			}

			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}

	before, err := settled(time.Minute)
	if err != nil {
		return err
	}

	f.prompt = strings.Map(typed, f.prompt)
	io.WriteString(a.Told, f.prompt)

	// Pasted as a bracketed paste, the prompt's own newlines do not submit it.
	for _, step := range [][]string{
		{"load-buffer", "-b", t.session, "-"},
		{"paste-buffer", "-p", "-d", "-b", t.session, "-t", t.session},
		{"send-keys", "-t", t.session, "Enter"},
	} {
		if _, err := t.run(f.prompt, step...); err != nil {
			return err
		}
	}

	// The screen has to move before it can be said to have settled again.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Second):
	}

	after, err := settled(0)
	if err != nil {
		return err
	}

	io.WriteString(a.Heard, after)

	// The answer may call a tool the way the prompt told it to, as any CLI's may.
	found := callsIn(a.Request)
	said := gained(before, after, f.prompt, ready)
	if said == "" {
		return fmt.Errorf("%s showed no answer", cr.Name)
	}

	answer := found.text(said)
	for _, e := range append(answer, found.end("end")...) {
		emit(e)
	}

	return nil
}

// terminal is a tmux server of its own, showing a terminal to one program.
type terminal struct {
	bin, socket, session string

	dir string
	env []string
}

// terminal starts a program in one. tmux itself runs as it is, the program in the sandbox.
func (p *Local) terminal(
	cr *config.Credential, dir string, env, argv []string,
) (*terminal, error) {
	sockets := filepath.Join(p.Dir, "tmux") // whoever reaches one is out of the sandbox
	if err := os.MkdirAll(sockets, 0o700); err != nil {
		return nil, err
	}

	bin, err := exec.LookPath("tmux") // on this machine, whatever the PATH of the credential
	if err != nil {
		return nil, errors.New("tmux is not installed: it is on no PATH gyrouter has")
	}

	program, err := p.confined(cr, dir, argv)
	if err != nil {
		return nil, err
	}

	session := "gy-" + strings.ToLower(rand.Text()[:8])
	t := &terminal{
		bin: bin, socket: filepath.Join(sockets, session), session: session, dir: dir, env: env,
	}

	// A program that ends leaves its last words on the screen.
	open := []string{"start-server", ";", "set-option", "-g", "remain-on-exit", "on", ";",
		"new-session", "-d", "-s", session, "-x", "200", "-y", "50"}
	if _, err := t.run("", append(open, program...)...); err != nil {
		return nil, err
	}

	return t, nil
}

func (t *terminal) run(stdin string, args ...string) (string, error) {
	cmd := exec.Command(t.bin, append([]string{"-S", t.socket}, args...)...)
	cmd.Dir, cmd.Env, cmd.Stdin = t.dir, t.env, strings.NewReader(stdin)

	out, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("tmux %s: %s", args[0], strings.TrimSpace(string(out)))
	}

	return string(out), err
}

func (t *terminal) close() {
	t.run("", "kill-server")
	os.Remove(t.socket)
}

// typed drops from a prompt what would end the paste and go on as keys pressed.
func typed(r rune) rune {
	if unicode.IsControl(r) && r != '\n' && r != '\t' {
		return -1
	}

	return r
}

// lastWords is the end of what a program left on its screen, above tmux's own word on it.
func lastWords(screen string) string {
	said, _, _ := strings.Cut(screen, "Pane is dead (")
	said = strings.TrimSpace(said)

	return cmp.Or(strings.ToValidUTF8(said[max(0, len(said)-300):], ""), "it said nothing")
}

// gained is what a screen shows that it did not before: the lines past what the two have
// in common, without the prompt as it was echoed and without the idle prompt that closes.
func gained(before, after, prompt string, ready *regexp.Regexp) string {
	old, lines := strings.Split(before, "\n"), strings.Split(after, "\n")

	same := 0
	for same < len(old)-1 && same < len(lines) && old[same] == lines[same] {
		same++
	}

	lines = lines[same:]

	// The prompt echoes whole: its last line closes every turn of it, so the answer starts
	// past as many lines ending so as the prompt has.
	asked := strings.Split(strings.TrimSpace(prompt), "\n")
	echo := strings.TrimSpace(asked[len(asked)-1])

	echoed := 0
	for _, line := range asked {
		if strings.HasSuffix(strings.TrimSpace(line), echo) {
			echoed++
		}
	}

	for i, line := range lines {
		if strings.HasSuffix(strings.TrimSpace(line), echo) {
			if echoed--; echoed == 0 {
				lines = lines[i+1:]
				break
			}
		}
	}

	for len(lines) > 0 && (strings.TrimSpace(lines[len(lines)-1]) == "" ||
		ready.MatchString(lines[len(lines)-1])) {
		lines = lines[:len(lines)-1]
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}
