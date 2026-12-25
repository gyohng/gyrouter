import { api } from '@/api/http'
import type { Credential } from '@/stores/config'

type Note = { says: string; at?: string }

export type Cli = {
  login: string
  isOurs: boolean // to install and update: one given by its path is not
  installer: string // the program that does
  training: Note | undefined
  terms: Note | undefined
}

// How each CLI signs in where there is no browser beside it.
const LOGINS: Record<string, string> = {
  claude: 'auth login',
  codex: 'login --device-auth',
  agy: 'login --no-browser',
  grok: 'login --device-code',
  opencode: 'auth login',
}

// Whether a vendor trains on what an account sends is set there, and no CLI tells a program.
const TRAINING: Record<string, Note> = {
  claude: {
    says: 'Whether Anthropic trains on what this account sends is set at claude.ai.',
    at: 'https://claude.ai/settings/data-privacy-controls',
  },
  codex: {
    says: "Whether OpenAI trains on what this account sends is set in ChatGPT's data controls.",
    at: 'https://chatgpt.com/#settings',
  },
  agy: {
    says: 'Google uses what this account sends to improve its models, unless Enable Telemetry is off in /config of agy. While gyrouter opts out, it switches it off.',
    at: 'https://antigravity.google/docs/settings',
  },
  grok: { says: 'Whether xAI trains on what this account sends is set in /privacy of grok.' },
  opencode: {
    says: 'Google may train on what a Google AI Ultra plan sends from here. Use Antigravity for that plan.',
    at: 'https://aistudio.google.com/docs/google-ai-plan-in-other-apps',
  },
}

// The vendors known to suspend accounts for a use like this one.
const TERMS: Record<string, Note> = {
  agy: {
    says: "With a Google plan, this may break Google's terms: Antigravity is not to be a model behind other agents. Google enforces them, and may suspend the account's access to Antigravity.",
    at: 'https://antigravity.google/terms',
  },
}

export function cliOf({ command }: Credential): Cli | undefined {
  const path = command.split(' ')[0]!,
    name = path.slice(path.lastIndexOf('/') + 1),
    login = LOGINS[name]

  if (!login) return

  return {
    login: `${path} ${login}`,
    isOurs: !path.includes('/'),
    installer: name === 'agy' ? 'curl' : 'npm',
    training: TRAINING[name],
    terms: TERMS[name],
  }
}

export type Version = {
  installed: string // empty when it is not
  latest?: string // where that can be told
  isOwn: boolean // in the credential's home, and not the machine's or the image's
}

export function versionOf(credential: string) {
  return api<Version>(`/credentials/${credential}/version`)
}

// install puts the latest version of its CLI in the credential's home.
export function install(credential: string) {
  return api<Version>(`/credentials/${credential}/version`, {})
}
