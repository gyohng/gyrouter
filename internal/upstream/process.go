package upstream

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gyohng/gyrouter/internal/config"
	"github.com/gyohng/gyrouter/internal/dialect"
)

// Local runs the processes that stand for accounts: a vendor's CLI, an agent, a script.
// What keeps two accounts apart is that each credential's process has a home of its own
// and none of gyrouter's environment.
type Local struct {
	Dir string // the data directory: homes are under cli
	Log *slog.Logger

	Sandbox   string          // what the auto sandbox is on this machine; Check finds it
	Sandboxes []string        // and which others work here
	Homes     func() []string // the homes credentials were given by hand, to hide from one another
	OptOut    func() bool     // whether to switch the CLIs' telemetry off, as is done without it

	starts sync.Map // of *sync.Mutex by credential: held while its agent is started

	mu     sync.Mutex
	agents map[string]*agent // acp: the agent running for a credential
	silent map[string]string // agy: what a credential was launched from when its telemetry was seen off

	seeing  sync.Mutex
	windows map[string]seen // by credential
}

// Ask is one request put to a process.
type Ask struct {
	Request *dialect.Request
	Model   string // the upstream's name for the model
	Effort  string // the level to ask for, in the upstream's word; "" leaves it unsaid

	Told  io.Writer // is written what the process is handed
	Heard io.Writer // and what it prints
}

// Run puts a request to the process behind a credential and hands the answer on event by
// event. What the process itself reports as wrong arrives as an error event, in its own
// words; the error returned is that it could not be run at all.
func (p *Local) Run(
	ctx context.Context, cr *config.Credential, a Ask, emit func(dialect.Event),
) error {
	// A script reads the request whole, media and all; an agent is only told of them.
	if kind := unheard(a.Request); kind != "" && cr.Method != "script" {
		return Unfit(fmt.Sprintf("%s takes no %s", cr.Name, kind))
	}

	emit(dialect.Event{Kind: "start", Model: a.Model})

	switch cr.Method {
	case "cli":
		if p.runsAsAgent(cr) {
			return p.acp(ctx, beside(cr, "acp"), a, emit)
		}

		return p.cli(ctx, cr, a, emit)
	case "acp":
		if cr.Driver == "codex" {
			return p.thread(ctx, cr, a, emit)
		}

		return p.acp(ctx, cr, a, emit)
	case "tmux":
		return p.tmux(ctx, cr, a, emit)
	}

	return p.script(ctx, cr, a, emit)
}

// Unfit is a request a process cannot be given, whatever state its account is in.
type Unfit string

func (u Unfit) Error() string { return string(u) }

// Levels are the reasoning efforts a credential's CLI takes by name, where that is known.
func Levels(cr *config.Credential) []string { return drivers[cr.Driver].levels }

// Home is where a credential's process lives, and all there is of it: the CLI itself, where one
// was installed for this credential, its login, its settings. It is absolute, as the process
// runs in a directory of its own.
func (p *Local) Home(cr *config.Credential) string {
	if cr.Dir == "" {
		return filepath.Join(p.Dir, "cli", cr.ID)
	}

	dir := cr.Dir
	if rest, ok := strings.CutPrefix(dir, "~"); ok && (rest == "" || rest[0] == '/') {
		dir = os.Getenv("HOME") + rest
	}

	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}

	return dir
}

// ownDir is what gyrouter keeps in a credential's home: the directories its processes run in.
const ownDir = ".gyrouter"

// path is the PATH of a credential's process that sets none of its own: what is installed in
// its home first, then gyrouter's.
func path(home string) string {
	return filepath.Join(home, ".local", "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
}

// Env is the environment of a credential's process in a scratch directory, where whatever is
// temporary goes, built from nothing: a vendor's key in gyrouter's own environment must never
// stand in for a login.
func (p *Local) Env(cr *config.Credential, scratch string) []string {
	home := p.Home(cr)

	env := []string{
		"HOME=" + home, "PATH=" + path(home), "TERM=xterm-256color",
		"NPM_CONFIG_PREFIX=" + filepath.Join(home, ".local"),
		"NPM_CONFIG_CACHE=" + filepath.Join(scratch, ".npm"), "TMPDIR=" + scratch,
		"CLAUDE_CODE_TMPDIR=" + scratch, // or it is /tmp for Claude Code, whatever TMPDIR says
		"LANG=" + cmp.Or(os.Getenv("LANG"), "C.UTF-8"),
	}
	if p.optsOut() {
		env = append(env, unwatched...)
	}

	for _, name := range []string{"USER", "LOGNAME"} {
		if v := os.Getenv(name); v != "" {
			env = append(env, name+"="+v)
		}
	}

	set, _ := config.Pairs(cr.Env, "=")
	for _, kv := range set {
		env = append(env, kv[0]+"="+strings.ReplaceAll(kv[1], "{dir}", home))
	}

	return env
}

// Shell is a shell where a credential's processes run, for the operator to sign its CLI in or
// to install it: in its home, with its environment, inside its sandbox. ended clears up after it.
func (p *Local) Shell(cr *config.Credential) (shell *exec.Cmd, ended func(), err error) {
	dir, ended, err := p.scratch(cr)
	if err != nil {
		return nil, nil, err
	}

	var (
		home = p.Home(cr)
		argv = p.nested(cr, dir, []string{"sh", "-c", `cd "$HOME"; exec sh`}, true)
	)

	if cr.Sandbox != "docker" || inContainer() {
		argv, err = p.confined(cr, home, []string{cmp.Or(os.Getenv("SHELL"), "/bin/sh")})
		if err != nil {
			ended()
			return nil, nil, err
		}
	}

	shell = exec.Command(argv[0], argv[1:]...)
	shell.Dir, shell.Env = home, p.Env(cr, dir)

	return shell, ended, nil
}

// scratch makes an empty directory in the home for one request to run in, and returns how to
// remove it, with all that was left there.
func (p *Local) scratch(cr *config.Credential) (dir string, remove func(), err error) {
	at := filepath.Join(p.Home(cr), ownDir)
	if err := os.MkdirAll(at, 0o700); err != nil {
		return "", nil, err
	}

	dir, err = os.MkdirTemp(at, "")

	return dir, func() { os.RemoveAll(dir) }, err
}

// command is argv made ready to run for a credential: in dir, with the credential's
// environment, inside its sandbox, and in a session of its own, with no hold on the terminal
// gyrouter was started from. Cancelling ctx interrupts it; reap ends whatever is left of it.
func (p *Local) command(
	ctx context.Context, cr *config.Credential, dir string, argv []string,
) (*exec.Cmd, error) {
	argv, err := p.confined(cr, dir, argv)
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, p.Env(cr, dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = 2 * time.Second

	return cmd, nil
}

// Output runs a command the way a credential's requests are run, and returns what it
// printed.
func (p *Local) Output(ctx context.Context, cr *config.Credential, argv ...string) ([]byte, error) {
	dir, remove, err := p.scratch(cr)
	if err != nil {
		return nil, err
	}
	defer remove()

	cmd, err := p.command(ctx, cr, dir, argv)
	if err != nil {
		return nil, err
	}

	var said tail
	cmd.Stderr = &said

	out, err := cmd.Output()
	reap(cmd)

	if err != nil {
		return nil, errors.New(said.failure(argv[0], err))
	}

	return out, nil
}

// reap kills what a finished command left running in its group.
func reap(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// find looks a program up on the PATH its process will have, which is not gyrouter's own, passing
// over those that are hidden from it.
func find(name string, env []string, isHidden func(bin string) bool) (string, error) {
	if strings.ContainsRune(name, filepath.Separator) {
		return name, nil
	}

	for _, dir := range filepath.SplitList(pathOf(env)) {
		full := filepath.Join(dir, name)
		if info, err := os.Stat(full); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 &&
			!isHidden(real(full)) {
			return full, nil
		}
	}

	return "", fmt.Errorf("%s is not installed: it is on no PATH this credential has", name)
}

// pathOf is the PATH in an environment. The last is the one the process gets: a credential's own
// overrides the default.
func pathOf(env []string) string {
	var path string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}

	return path
}

// Window is how much of one of a subscription's windows is used, as Claude Code reports
// it while it answers.
type Window struct {
	Used     float64 // 0 to 1
	ResetsAt int64   // unix seconds
	IsScoped bool    // for some models only, and by the id of the limit
}

type scoped struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    int64   `json:"resets_at"`
}

func (s scoped) window() Window {
	return Window{Used: s.Utilization, ResetsAt: s.ResetsAt, IsScoped: true}
}

func (p *Local) saw(credential string, w map[string]Window) {
	if len(w) == 0 {
		return
	}

	p.seeing.Lock()
	defer p.seeing.Unlock()

	if p.windows == nil {
		p.windows = map[string]seen{}
	}

	p.windows[credential] = seen{w, time.Now()}
}

// Windows is what a credential's CLI last said of its limits, and when it said so.
func (p *Local) Windows(credential string) (map[string]Window, time.Time) {
	p.seeing.Lock()
	defer p.seeing.Unlock()

	return p.windows[credential].windows, p.windows[credential].at
}

type seen struct {
	windows map[string]Window
	at      time.Time
}

// tail keeps the end of what a process wrote to stderr, to say why it failed.
type tail struct{ kept []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.kept = append(t.kept, p...)
	if len(t.kept) > 4<<10 {
		t.kept = t.kept[len(t.kept)-2<<10:]
	}

	return len(p), nil
}

func (t *tail) isEmpty() bool { return strings.TrimSpace(string(t.kept)) == "" }

// failure is what a process that ended badly has to say for itself.
func (t *tail) failure(name string, err error) string {
	said := strings.TrimSpace(string(t.kept))

	var exit *exec.ExitError
	if said == "" || !errors.As(err, &exit) {
		return fmt.Sprintf("%s: %v %s", name, err, said)
	}

	return said
}
