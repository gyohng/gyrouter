package upstream

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
)

// A sandbox confines what a credential's process sees of the file system, on top of the
// home and the environment that already keep accounts apart. Inside one the system is
// read-only and some of it is not there at all: the data directory, anybody's home,
// another credential's home wherever that was put. Then come the process's own home,
// writable, and what every home shares.

// Check finds the strongest sandbox that works on this machine. That is what auto means
// from then on, and what the Credentials page says, so that sandboxed never means
// silently not.
func (p *Local) Check(ctx context.Context) {
	p.Sandbox = "none"

	probe := &config.Credential{ID: ".probe"}
	home := p.Home(probe)

	if os.MkdirAll(home, 0o700) != nil {
		return
	}
	defer os.RemoveAll(home)

	// Reading a file in the home, not just starting a program: Landlock knows files by
	// inode, and on a file system that does not keep them, such as Docker Desktop's bind
	// mounts, it starts programs but refuses everything in the data directory.
	file := filepath.Join(home, "probe")
	if os.WriteFile(file, nil, 0o600) != nil {
		return
	}

	for _, mode := range []string{"bwrap", "landlock"} {
		probe.Sandbox = mode

		argv, err := p.confined(probe, home, []string{"cat", file})
		if err != nil {
			continue
		}

		if exec.CommandContext(ctx, argv[0], argv[1:]...).Run() == nil {
			p.Sandbox = mode
			return
		}
	}
}

// confined is a command as it is run for a credential in dir: the program found on the
// PATH the credential has, inside the sandbox it asks for.
func (p *Local) confined(cr *config.Credential, dir string, argv []string) ([]string, error) {
	mode, home := cr.Sandbox, p.Home(cr)
	if mode == "auto" || mode == "" {
		mode = p.Sandbox
	}

	if mode == "docker" {
		return p.nested(cr, dir, argv), nil
	}

	bin, err := find(argv[0], p.Env(cr))
	if err != nil {
		return nil, err
	}

	argv = append([]string{bin}, argv[1:]...)

	switch mode {
	case "bwrap":
		shared := p.shared()
		mounts := [][]string{{"--ro-bind", shared, shared}, {"--bind", home, home}}

		for _, dir := range p.hidden(home) {
			mounts = append(mounts, []string{"--tmpfs", dir})
		}

		// A mount covers what was mounted beneath it before, so the outer ones go first.
		slices.SortFunc(mounts, func(a, b []string) int { return strings.Compare(a[1], b[1]) })

		wrap := []string{onHost("bwrap"), "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
		wrap = append(wrap, "--tmpfs", "/tmp")

		for _, m := range mounts {
			wrap = append(wrap, m...)
		}

		wrap = append(wrap, "--unshare-pid", "--die-with-parent", "--")

		return append(wrap, argv...), os.MkdirAll(shared, 0o755)

	case "landlock":
		// Landlock only allows, so it cannot take the data back out of a home that holds it.
		if in, err := filepath.Rel(home, p.Dir); err == nil && filepath.IsLocal(in) {
			return nil, fmt.Errorf("landlock cannot hide gyrouter's data, which is inside %s: "+
				"give %s another home, or another sandbox", home, cr.Name)
		}

		self, err := os.Executable()
		wrap := append([]string{self, "confine", home, p.shared()}, p.hidden(home)...)

		return append(append(wrap, "--"), argv...), err
	}

	return argv, nil
}

// hidden lists what a sandboxed process of the credential living in home must not see.
func (p *Local) hidden(home string) []string {
	dirs := []string{p.Dir, "/root", "/home", "/Users"}

	if own, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, own)
	}

	if p.Homes != nil {
		dirs = append(dirs, p.Homes()...)
	}

	var out []string

	for _, dir := range dirs {
		dir, err := filepath.Abs(dir)
		if err != nil || dir == home || slices.Contains(out, dir) {
			continue
		}

		if _, err := os.Stat(dir); err == nil {
			out = append(out, dir)
		}
	}

	return out
}

// onHost is a sandbox's program as this machine has it: tmux starts it with the PATH the
// credential gives its own program.
func onHost(name string) string {
	if bin, err := exec.LookPath(name); err == nil {
		return bin
	}

	return name
}

// nested runs the command in a container of its own. The Docker daemon has to see the
// home at the path gyrouter does. The init passes on the signal that ends it: a program that
// is a container's first process ignores one it does not handle, and would run on.
func (p *Local) nested(cr *config.Credential, dir string, argv []string) []string {
	home := p.Home(cr)
	wrap := []string{onHost("docker"), "run", "--rm", "--init", "-i",
		"-v", home + ":" + home, "-w", dir}
	if cr.Method == "tmux" {
		wrap = append(wrap, "-t") // what tmux shows is a terminal
	}

	for _, kv := range p.Env(cr) {
		if kv != "PATH="+p.path() { // the image has its own, unless the credential sets one
			wrap = append(wrap, "-e", kv)
		}
	}

	return append(append(wrap, cr.Image), argv...)
}
