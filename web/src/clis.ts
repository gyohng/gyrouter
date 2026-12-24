import type { Credential } from '@/stores/config'

export type Cli = { login: string; install: string }

const AGY = 'https://antigravity.google/cli/install.sh'

// How each CLI signs in where there is no browser beside it, and how it is installed for every
// credential.
const CLIS: Record<string, Cli> = {
  claude: {
    login: 'claude auth login',
    install: 'npm install -g @anthropic-ai/claude-code',
  },
  codex: {
    login: 'codex login --device-auth',
    install: 'npm install -g @openai/codex',
  },
  agy: {
    login: 'agy login --no-browser',
    install: `curl -fsSL ${AGY} | bash -s -- --dir "$NPM_CONFIG_PREFIX/bin"`,
  },
  grok: {
    login: 'grok login --device-code',
    install: 'npm install -g @xai-official/grok',
  },
  opencode: {
    login: 'opencode auth login',
    install: 'npm install -g opencode-ai',
  },
}

// One given by its path signs in by that path, and is not ours to install.
export function cliOf({ command }: Credential): Cli | undefined {
  const path = command.split(' ')[0]!,
    cli = CLIS[path.slice(path.lastIndexOf('/') + 1)]

  if (!cli) return

  const login = path + cli.login.slice(cli.login.indexOf(' '))
  return { login, install: path.includes('/') ? '' : cli.install }
}
