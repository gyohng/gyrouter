import { api } from '@/api/http'
import type { Credential } from '@/stores/config'

export type Cli = {
  login: string
  isOurs: boolean // to install and update: one given by its path is not
}

// How each CLI signs in where there is no browser beside it.
const LOGINS: Record<string, string> = {
  claude: 'auth login',
  codex: 'login --device-auth',
  agy: 'login --no-browser',
  grok: 'login --device-code',
  opencode: 'auth login',
}

export function cliOf({ command }: Credential): Cli | undefined {
  const path = command.split(' ')[0]!,
    login = LOGINS[path.slice(path.lastIndexOf('/') + 1)]

  return login ? { login: `${path} ${login}`, isOurs: !path.includes('/') } : undefined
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
