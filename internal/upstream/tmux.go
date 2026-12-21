package upstream

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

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
	f := flatten(a.Request, false)
	if _, err := f.shown("a terminal", false, false); err != nil {
		return err
	}

	dir, remove, err := p.scratch(cr)
	if err != nil {
		return err
	}
	defer remove()

	var (
		ready   = regexp.MustCompile(cr.Ready)
		session = "gy-" + strings.ToLower(rand.Text()[:8])
		socket  = filepath.Join(p.own(cr, "tmp"), "tmux")
		env     = p.Env(cr)
	)

	bin, err := find("tmux", []string{"PATH=" + p.path()}) // on this machine, whatever its PATH
	if err != nil {
		return err
	}

	// tmux itself runs as it is; what it shows a terminal to runs in the sandbox, started
	// on the model asked for where its command names one: claude --model {model}.
	command := strings.ReplaceAll(cr.Command, "{model}", a.Model)

	program, err := p.confined(cr, dir, strings.Fields(command))
	if err != nil {
		return err
	}

	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(bin, append([]string{"-S", socket}, args...)...)
		cmd.Dir, cmd.Env, cmd.Stdin = dir, env, strings.NewReader(stdin)

		out, err := cmd.CombinedOutput()
		if err != nil {
			err = fmt.Errorf("tmux %s: %s", args[0], strings.TrimSpace(string(out)))
		}

		return string(out), err
	}

	// settled waits until the screen shows the idle prompt and has stopped changing.
	settled := func() (string, error) {
		last := ""

		for {
			screen, err := run("", "capture-pane", "-p", "-J", "-S", "-", "-t", session)
			if err != nil {
				return "", err
			}

			screen = strings.TrimRight(screen, "\n ")
			bottom := screen[strings.LastIndexByte(screen, '\n')+1:]

			if screen == last && ready.MatchString(bottom) {
				return screen, nil
			}

			last = screen

			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}

	open := []string{"new-session", "-d", "-s", session, "-x", "200", "-y", "50"}
	if _, err := run("", append(open, program...)...); err != nil {
		return err
	}
	defer run("", "kill-session", "-t", session)

	before, err := settled()
	if err != nil {
		return err
	}

	io.WriteString(a.Told, f.prompt)

	// Pasted as a bracketed paste, the prompt's own newlines do not submit it.
	for _, step := range [][]string{
		{"load-buffer", "-b", session, "-"},
		{"paste-buffer", "-p", "-d", "-b", session, "-t", session},
		{"send-keys", "-t", session, "Enter"},
	} {
		if _, err := run(f.prompt, step...); err != nil {
			return err
		}
	}

	// The screen has to move before it can be said to have settled again.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Second):
	}

	after, err := settled()
	if err != nil {
		return err
	}

	io.WriteString(a.Heard, after)

	// The answer may call a tool the way the prompt told it to, as any CLI's may.
	found := callsIn(a.Request)
	answer := found.text(gained(before, after, f.prompt, ready))
	for _, e := range append(answer, found.end("end")...) {
		emit(e)
	}

	return nil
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
