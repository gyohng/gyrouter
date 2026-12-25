package upstream

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/gyohng/gyrouter/internal/config"
)

// A sandbox confines what a credential's process sees of the file system, on top of the
// home and the environment that already keep accounts apart. Inside one the system is
// read-only and some of it is not there at all: the data directory, anybody's home, other
// disks, another credential's home wherever that was put. Then comes the process's own home,
// writable.

// Check finds the sandboxes that work on this machine. The first of them, the strongest, is what
// auto means from then on; the others can be asked for by name, and one that is not among them
// is refused, so that sandboxed never means silently not.
func (p *Local) Check(ctx context.Context) {
	p.Sandbox, p.Sandboxes = "none", nil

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

	for _, mode := range []string{"bwrap", "landlock", "seatbelt"} {
		argv, err := p.wrapped(mode, probe, home, []string{"/bin/cat", file})
		if err == nil && exec.CommandContext(ctx, argv[0], argv[1:]...).Run() == nil {
			p.Sandboxes = append(p.Sandboxes, mode)
		}
	}

	if len(p.Sandboxes) > 0 {
		p.Sandbox = p.Sandboxes[0]
	}

	// Its client alone may be here, as it is in gyrouter's own image, or wait for a daemon that
	// does not answer: so it goes last.
	if exec.CommandContext(ctx, onHost("docker"), "version").Run() == nil {
		p.Sandboxes = append(p.Sandboxes, "docker")
	}
}

// mode is the sandbox a credential's processes run in.
func (p *Local) mode(cr *config.Credential) string {
	if cr.Sandbox == "" || cr.Sandbox == "auto" {
		return p.Sandbox
	}

	return cr.Sandbox
}

// confined is a command as it is run for a credential in dir: the program found on the
// PATH the credential has, inside the sandbox it asks for.
func (p *Local) confined(cr *config.Credential, dir string, argv []string) ([]string, error) {
	mode := p.mode(cr)

	switch {
	case mode == "docker":
		return p.nested(cr, dir, argv, cr.Method == "tmux"), nil // whose daemon may have been started since
	case mode != p.Sandbox && mode != "none" && !slices.Contains(p.Sandboxes, mode):
		return nil, fmt.Errorf("%s is to run in the sandbox %s, which does not work on this machine",
			cr.Name, mode)
	}

	bin, err := p.find(cr, argv[0])
	if err != nil {
		return nil, err
	}

	return p.wrapped(mode, cr, p.Home(cr), append([]string{bin}, argv[1:]...))
}

// noKeychain keeps a process off macOS's keychain, whatever its sandbox: a login belongs in the
// credential's home. There is no keychain in that, and macOS would ask at the screen for one to
// keep the login in. Refused, the CLIs keep it in a file, as they do on Linux.
const noKeychain = `(version 1)(allow default)(deny mach-lookup ` +
	`(global-name "com.apple.SecurityServer") (global-name "com.apple.securityd.xpc") ` +
	`(global-name "com.apple.authd"))` // which is what asks at the screen

// wrapped is a command inside one of the sandboxes of this machine itself.
func (p *Local) wrapped(
	mode string, cr *config.Credential, home string, argv []string,
) ([]string, error) {
	// Landlock only allows, so it cannot take the data back out of a home that holds it. Seatbelt
	// can, but not once a directory around it is moved.
	if (mode == "landlock" || mode == "seatbelt") && isWithin(real(home), real(p.Dir)) {
		return nil, fmt.Errorf("%s cannot hide gyrouter's data, which is inside %s: "+
			"give %s another home, or another sandbox", mode, home, cr.Name)
	}

	switch mode {
	case "bwrap":
		mounts := [][]string{{"--bind", home, home}}

		for _, dir := range p.hidden(home) {
			mounts = append(mounts, []string{"--tmpfs", dir})
		}

		// A mount covers what was mounted beneath it before, so the outer ones go first.
		slices.SortFunc(mounts, func(a, b []string) int { return strings.Compare(a[1], b[1]) })

		wrap := []string{onHost("bwrap"), "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
		for _, m := range mounts {
			wrap = append(wrap, m...)
		}

		wrap = append(wrap, "--unshare-pid", "--die-with-parent", "--")

		return append(wrap, argv...), nil

	case "landlock":
		self, err := os.Executable()
		wrap := append([]string{self, "confine", home}, p.hidden(home)...)

		return append(append(wrap, "--"), argv...), err

	case "seatbelt":
		return append([]string{onHost("sandbox-exec"), "-p", p.profile(cr, home, argv[0])}, argv...), nil
	}

	if runtime.GOOS == "darwin" {
		return append([]string{onHost("sandbox-exec"), "-p", noKeychain}, argv...), nil
	}

	return argv, nil
}

// profile is Seatbelt's, macOS's own sandbox. The last rule that fits a path counts, so the rules
// of outer directories go first. On a Mac programs live in the user's home, which is hidden:
// those of the credential's PATH are left to read. So are names and dates everywhere, without
// which Node cannot follow a path down to the credential's own home.
func (p *Local) profile(cr *config.Credential, home, bin string) string {
	rules := map[string]string{}

	readable := programs(bin, p.Env(cr))
	if own, err := p.find(cr, Program(cr)); err == nil { // which a shell may start
		readable = append(readable, programs(own, nil)...)
	}

	for _, dir := range readable {
		rules[real(dir)] = "allow"
	}

	for _, dir := range p.hidden(home) {
		rules[real(dir)] = "deny"
	}
	rules[real(home)] = "allow"

	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`)

	var b strings.Builder
	b.WriteString(noKeychain + "(deny file-write*)")
	fmt.Fprintf(&b, `(allow file-write* (subpath "/dev") (subpath "%s"))`, quoted.Replace(real(home)))

	for _, dir := range slices.Sorted(maps.Keys(rules)) {
		fmt.Fprintf(&b, `(%s file-read-data (subpath "%s"))`, rules[dir], quoted.Replace(dir))
	}

	return b.String()
}

// programs is where a program and what it starts are installed: the PATH, and what a link there
// leads to, with the packages around it.
func programs(bin string, env []string) []string {
	at := real(bin)
	dirs := append(filepath.SplitList(pathOf(env)), filepath.Dir(at))

	// What a shell starts is not known beforehand: npm, say, which is a link into these.
	for _, dir := range dirs {
		dirs = append(dirs, filepath.Join(filepath.Dir(real(dir)), "lib", "node_modules"))
	}

	if root, _, ok := strings.Cut(at, "/node_modules/"); ok {
		dirs = append(dirs, root+"/node_modules")
	}

	return slices.DeleteFunc(dirs, func(dir string) bool { return !filepath.IsAbs(dir) })
}

// find looks up a program that a credential's processes can start. On Linux a sandbox hides those
// in the operator's home, which a Mac's leaves to read.
func (p *Local) find(cr *config.Credential, name string) (string, error) {
	var hidden []string
	if mode := p.mode(cr); mode == "bwrap" || mode == "landlock" {
		hidden = p.hidden(p.Home(cr))
	}

	home := real(p.Home(cr))

	return find(name, p.Env(cr), func(bin string) bool {
		isIn := func(dir string) bool { return isWithin(real(dir), bin) }
		return !isWithin(home, bin) && slices.ContainsFunc(hidden, isIn)
	})
}

func isWithin(dir, path string) bool {
	in, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(in)
}

// real is a path without links, as the kernel sees it.
func real(path string) string {
	if at, err := filepath.EvalSymlinks(path); err == nil {
		return at
	}

	return path
}

// hidden lists what a sandboxed process of the credential living in home must not see.
func (p *Local) hidden(home string) []string {
	dirs := []string{p.Dir, "/root", "/home", "/Users", "/tmp", "/mnt", "/media", "/srv", "/Volumes"}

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
// is a container's first process ignores one it does not handle, and would run on. What is
// installed in the home goes before what the image has. isShown gives it a terminal.
func (p *Local) nested(cr *config.Credential, dir string, argv []string, isShown bool) []string {
	home := p.Home(cr)
	wrap := []string{onHost("docker"), "run", "--rm", "--init", "-i",
		"-v", home + ":" + home, "-w", dir}
	if isShown {
		wrap = append(wrap, "-t")
	}

	for _, kv := range p.Env(cr) {
		if kv != "PATH="+path(home) { // the image has its own, unless the credential sets one
			wrap = append(wrap, "-e", kv)
		}
	}

	const inside = `export PATH="$HOME/.local/bin:$PATH"; exec "$0" "$@"`

	return append(append(wrap, cr.Image, "sh", "-c", inside), argv...)
}
