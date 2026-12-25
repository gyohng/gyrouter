package upstream

import (
	"cmp"
	"os"
	"path/filepath"

	"github.com/gyohng/gyrouter/internal/config"
)

// A CLI is asked here the way an API is: it answers, and the tools it may call are the caller's.
// Its own read files and run commands for whoever holds an API key, so it is started without
// them, before the model is told of any, unless its credential lets it keep them.

// unwatched is what keeps the CLIs from reporting on their use. Some take any value for a yes.
var unwatched = []string{
	"DO_NOT_TRACK=1", "DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1", "DISABLE_FEEDBACK_COMMAND=1",
	"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	"GROK_TELEMETRY_ENABLED=0", "GROK_TELEMETRY_TRACE_UPLOAD=0", "GROK_FEEDBACK_ENABLED=0",
}

// codexUnwatched is the same for Codex, which reads no variable for it.
var codexUnwatched = []string{"-c", "analytics.enabled=false", "-c", "feedback.enabled=false"}

func (p *Local) optsOut() bool { return p.OptOut == nil || p.OptOut() }

// runsAsAgent tells agy, which has a switch for its telemetry only as `agy acp`.
func (p *Local) runsAsAgent(cr *config.Credential) bool {
	return cr.Method == "cli" && cr.Driver == "agy" && p.optsOut()
}

// nameOf is which CLI a credential runs, whatever its command is called where a driver tells.
func nameOf(cr *config.Credential) string {
	return cmp.Or(cr.Driver, filepath.Base(Program(cr)))
}

// What Codex is never to do here: fetch a hundred megabytes of plugins, start a daemon, or keep
// what nobody comes back to.
const codexQuiet = "apps=false,plugins=false,remote_plugin=false,tool_suggest=false," +
	"browser_use=false,computer_use=false,in_app_browser=false,hooks=false,memories=false," +
	"shell_snapshot=false,skill_mcp_dependency_install=false,daemon_auto_start=false"

// codexBare is what it has its own tools by.
const codexBare = "shell_tool=false,unified_exec=false,view_image=false,multi_agent=false," +
	"goals=false,sleep_tool=false,image_generation=false"

// codexArgs are for Codex however it is run. Its databases are of threads nobody comes back to,
// and go with the directory it runs in.
func (p *Local) codexArgs(cr *config.Credential, dir string) []string {
	args := []string{"-c", "sqlite_home=" + dir}
	if p.optsOut() {
		args = append(args, codexUnwatched...)
	}

	if cr.Tools {
		return append(args, "-c", "features={"+codexQuiet+"}")
	}

	return append(args, "-c", "web_search=disabled", "-c", "features={"+codexBare+","+codexQuiet+"}")
}

// codexSandbox is Codex's own, inside the credential's: a sandbox does not start in a sandbox.
func codexSandbox(cr *config.Credential) string {
	if cr.Tools {
		return "danger-full-access"
	}

	return "read-only"
}

// grokTools are Grok Build's own tools. It took `--tools ""` for none until it did not, and a
// profile with an empty list has them all, so they are named one by one.
const grokTools = "run_terminal_command,read_file,search_replace,list_dir,grep," +
	"kill_command_or_subagent,todo_write,get_command_or_subagent_output," +
	"wait_commands_or_subagents,spawn_subagent,scheduler_create,scheduler_delete," +
	"scheduler_list,monitor,search_tool,use_tool,workflow,enter_plan_mode,exit_plan_mode," +
	"ask_user_question,send_feedback,web_search,web_fetch,image_gen,image_edit,image_to_video," +
	"reference_to_video,write"

const grokBare = "---\nname: plain\ndescription: Answers, and has no tools\n" +
	"disallowedTools: " + grokTools + "\n---\nAnswer the message.\n"

// agyBare is an agent of Antigravity's, which finds it in the directory it is started in.
const agyBare = "---\nname: plain\ndescription: Answers, and has no tools\n" +
	"tools: []\ninheritMcp: false\nmainAgent: true\n---\nAnswer the message.\n"

// agyDenies is for the day an empty list of tools means something else to it.
const agyDenies = `{"permissions":{"deny":["read_file(*)","write_file(*)","command(*)",` +
	`"read_url(*)","execute_url(*)","download_url(*)","mcp(*)"]}}`

func agyAgent(dir string) error {
	at := filepath.Join(dir, ".agents", "agents")
	if err := os.MkdirAll(at, 0o700); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(at, "plain.md"), []byte(agyBare), 0o600)
}

const opencodeBare = `{"permissions":[{"action":"*","resource":"*","effect":"deny"}],` +
	`"update":"disable","share":"disabled"}`

// stripped is a credential whose agent is started in dir without tools of its own. One gyrouter
// does not know has them, and is stopped when it reaches for one.
func stripped(cr config.Credential, dir string) (*config.Credential, error) {
	var (
		file = filepath.Join(dir, "plain")
		err  error
	)

	switch nameOf(&cr) {
	case "agy":
		cr.Command += " --agent plain"
		err = agyAgent(dir)

	case "grok":
		cr.Env = "GROK_AGENT=" + file + "\n" + cr.Env
		err = os.WriteFile(file, []byte(grokBare), 0o600)

	case "opencode":
		cr.Env = "OPENCODE_CONFIG=" + file + "\n" + cr.Env
		err = os.WriteFile(file, []byte(opencodeBare), 0o600)
	}

	return &cr, err
}
