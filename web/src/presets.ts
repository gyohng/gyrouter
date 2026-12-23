import {
  config,
  newCredential,
  unused,
  type Compat,
  type Credential,
  type Extra,
} from '@/stores/config'
import { state } from '@/stores/state'

// A preset fills the credential form and nothing else: the server knows nothing of it, and
// everything it fills stays editable.
export type Preset = {
  name: string
  says: string // the line under its name in the grid
  also?: string // what else it is looked for by
  apis?: string[] // an endpoint: its dialects, preferred first
  keys?: RegExp // how its keys begin, where that tells them from others'
  baseURL?: string
  compat?: Compat
  extra?: Extra
  headers?: string
  oauth?: Credential['oauth'] // an account signed in to, in place of a key
  method?: string // a process: cli | acp | tmux | script
  driver?: string
  command?: string
  ready?: string
}

const chat = ['chat'],
  local = ['chat', 'completions']

const effort = { thinking: 'effort' },
  toggle = { thinking: 'toggle', replayReasoning: true },
  template = { thinking: 'template' }

// A SuperGrok or X Premium account, signed in to and asked the way Grok Build does.
const grok = {
  deviceURL: 'https://auth.x.ai/oauth2/device/code',
  tokenURL: 'https://auth.x.ai/oauth2/token',
  clientID: 'b1a00492-073a-47ea-816f-4c329264a828',
  scope: 'openid profile email offline_access grok-cli:access api:access',
}

const GROK_HEADERS = `X-XAI-Token-Auth: xai-grok-cli
x-grok-client-version: 1.0.98
x-grok-model-override: {model}`

export const groups: { title: string; presets: Preset[] }[] = [
  {
    title: 'APIs',
    presets: [
      {
        name: 'OpenAI',
        also: 'gpt chatgpt',
        says: 'responses, chat',
        keys: /^sk-(proj|svcacct)-/,
        apis: ['responses', 'chat'],
        baseURL: 'https://api.openai.com/v1',
        compat: { ...effort, maxTokens: 'max_completion_tokens', promptCacheKey: true },
      },
      {
        name: 'Anthropic',
        also: 'opus sonnet haiku fable',
        says: 'messages',
        keys: /^sk-ant-(?!oat)/,
        apis: ['messages'],
        baseURL: 'https://api.anthropic.com/v1',
        compat: { thinking: 'adaptive' },
      },
      {
        name: 'OpenRouter',
        says: 'chat',
        keys: /^sk-or-/,
        apis: chat,
        baseURL: 'https://openrouter.ai/api/v1',
        compat: { thinking: 'reasoning', cacheControl: true },
      },
      {
        name: 'Z.ai GLM',
        also: 'zai zhipu bigmodel',
        says: 'chat · coding plan',
        apis: chat,
        baseURL: 'https://api.z.ai/api/coding/paas/v4',
        compat: { ...toggle, maxTokens: 'max_tokens' },
        extra: { chat: { thinking: { clear_thinking: false } } },
      },
      {
        name: 'Kimi',
        also: 'moonshot k2',
        says: 'chat · coding plan',
        keys: /^sk-kimi-/,
        apis: chat,
        baseURL: 'https://api.kimi.com/coding/v1',
        compat: toggle,
      },
      {
        name: 'DeepSeek',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.deepseek.com/v1',
        compat: toggle,
      },
      {
        name: 'MiniMax',
        says: 'messages',
        apis: ['messages'],
        baseURL: 'https://api.minimax.io/anthropic/v1',
      },
      {
        name: 'xAI',
        says: 'chat',
        keys: /^xai-/,
        apis: chat,
        baseURL: 'https://api.x.ai/v1',
        compat: effort,
      },
      {
        name: 'Groq',
        says: 'chat',
        keys: /^gsk_/,
        apis: chat,
        baseURL: 'https://api.groq.com/openai/v1',
        compat: effort,
      },
      {
        name: 'Cerebras',
        says: 'chat',
        keys: /^csk-/,
        apis: chat,
        baseURL: 'https://api.cerebras.ai/v1',
        compat: effort,
      },
      {
        name: 'Mistral',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.mistral.ai/v1',
        compat: effort,
      },
      {
        name: 'Together',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.together.xyz/v1',
        compat: effort,
      },
      {
        name: 'Fireworks',
        says: 'chat',
        keys: /^fw_/,
        apis: chat,
        baseURL: 'https://api.fireworks.ai/inference/v1',
        compat: effort,
      },
      {
        name: 'NVIDIA',
        says: 'chat',
        keys: /^nvapi-/,
        apis: chat,
        baseURL: 'https://integrate.api.nvidia.com/v1',
        compat: effort,
      },
      {
        name: 'Gemini',
        also: 'google ai studio',
        says: 'chat, OpenAI-style',
        keys: /^(AIza|AQ\.)/,
        apis: chat,
        baseURL: 'https://generativelanguage.googleapis.com/v1beta/openai',
        compat: effort,
      },
      {
        name: 'Grok',
        also: 'supergrok premium',
        says: 'responses · sign in',
        apis: ['responses'],
        baseURL: 'https://cli-chat-proxy.grok.com/v1',
        compat: effort,
        headers: GROK_HEADERS,
        oauth: grok,
      },
    ],
  },
  {
    title: 'Local servers',
    presets: [
      {
        name: 'LM Studio',
        also: 'lmstudio',
        says: 'four dialects',
        apis: ['chat', 'responses', 'messages', 'completions'],
        baseURL: 'http://localhost:1234/v1',
      },
      {
        name: 'Ollama',
        says: 'chat, completions',
        apis: local,
        baseURL: 'http://localhost:11434/v1',
      },
      {
        name: 'vLLM',
        says: 'chat, completions',
        apis: local,
        baseURL: 'http://localhost:8000/v1',
        compat: template,
      },
      {
        name: 'llama.cpp',
        also: 'llamacpp gguf',
        says: 'chat, completions',
        apis: local,
        baseURL: 'http://localhost:8080/v1',
        compat: template,
      },
    ],
  },
  {
    title: 'Subscriptions, through their own CLI',
    presets: [
      // a subscription's token is for its CLI alone, which signs in by itself
      {
        name: 'Claude Code',
        also: 'opus sonnet haiku fable max pro',
        says: 'cli',
        keys: /^sk-ant-oat/,
        method: 'cli',
        driver: 'claude',
        command: 'claude',
      },
      {
        name: 'Codex',
        also: 'gpt chatgpt plus',
        says: 'cli',
        method: 'cli',
        driver: 'codex',
        command: 'codex',
      },
      {
        name: 'Antigravity',
        also: 'google',
        says: 'cli',
        method: 'cli',
        driver: 'agy',
        command: 'agy',
      },
      { name: 'Grok Build', says: 'cli', method: 'cli', driver: 'grok', command: 'grok' },
      {
        name: 'Codex app-server',
        says: 'streams',
        method: 'acp',
        driver: 'codex',
        command: 'codex app-server',
      },
      { name: 'Antigravity agent', says: 'acp', method: 'acp', command: 'agy acp' },
      { name: 'Grok agent', says: 'acp', method: 'acp', command: 'grok agent stdio' },
      { name: 'OpenCode agent', says: 'acp', method: 'acp', command: 'opencode acp' },
    ],
  },
  {
    title: 'Anything else',
    presets: [
      { name: 'Custom HTTP', says: 'any base URL', apis: chat, baseURL: '' },
      { name: 'Agent', says: 'acp · any command', method: 'acp' },
      { name: 'Script', says: 'a command per request', method: 'script' },
      { name: 'Terminal', says: 'tmux · a TUI', method: 'tmux', ready: '^>$' },
    ],
  },
]

// known is the preset for the endpoint a credential points at, where its quirks are not yet the
// preset's. One host may speak other dialects elsewhere, with quirks of their own.
export function known({ baseURL, apis, compat }: Credential) {
  if (!URL.canParse(baseURL)) return

  const { host } = new URL(baseURL)
  const preset = groups
    .flatMap(g => g.presets)
    .find(
      p => p.baseURL && new URL(p.baseURL).host === host && apis.every(a => p.apis!.includes(a))
    )

  const quirks = Object.entries(preset?.compat ?? {})
  if (quirks.some(([k, v]) => compat[k as keyof Compat] !== v)) return preset
}

export function isKey(text: string) {
  return /^[\w.-]{20,}$/.test(text)
}

export function ownerOf(key: string) {
  return groups.flatMap(g => g.presets).find(p => p.keys?.test(key))
}

// What a request adds to a base URL, by dialect.
const REQUESTS = {
  chat: '/chat/completions',
  completions: '/completions',
  responses: '/responses',
  messages: '/messages',
}

// This machine by its other names, the last being its name from inside a container.
const HERE = /^(127\.0\.0\.1|\[::1\]|host\.docker\.internal)$/

// reached is the address of a server on this machine as gyrouter has to call it: in a container,
// localhost is the container.
function reached(url: string) {
  if (!state.inDocker) return url
  return url.replace(/\/\/(localhost|127\.0\.0\.1|\[::1\])(?=[:/])/, '//host.docker.internal')
}

// fromURL is the credential an address starts: its preset's, or a custom one. The address may be a
// bare host, or have the path of a request on its end, which tells the dialect, or of the list.
// Without a scheme a port or a path tells it from a name: spark:8000, api.example.com/v1.
export function fromURL(text: string): Credential | undefined {
  let address = text
  if (/^[\w.-]+:\d+(\/|$)/.test(text)) address = `http://${text}`
  else if (/^[\w-]+(\.[\w-]+)+\//.test(text)) address = `https://${text}`

  if (!/^https?:/.test(address) || !URL.canParse(address)) return

  const { origin, hostname, pathname } = new URL(address),
    asLocal = (url: string) => (HERE.test(hostname) ? url.replace(hostname, 'localhost') : url),
    path = pathname.replace(/(\/models)?\/*$/, ''),
    [api, end = ''] = Object.entries(REQUESTS).find(([, end]) => path.endsWith(end)) ?? [],
    baseURL = origin + (pathname === '/' ? '/v1' : path.slice(0, path.length - end.length))

  const all = groups.flatMap(g => g.presets),
    preset = all
      .filter(p => p.baseURL && !p.oauth && (!api || p.apis!.includes(api)))
      .find(p => {
        const known = p.baseURL!
        return path ? known === asLocal(baseURL) : new URL(known).origin === asLocal(origin)
      })

  if (preset) {
    return { ...fresh(preset), baseURL: reached(preset.baseURL!.replace('localhost', hostname)) }
  }

  return {
    ...fresh(all.find(p => p.baseURL === '')!),
    name: unused(asLocal(hostname).replace(/^localhost$/, 'Local'), config.credentials),
    apis: [api ?? (path.includes('/anthropic') ? 'messages' : 'chat')],
    baseURL: reached(baseURL),
  }
}

// baseOf is a base URL as it was meant: whole, and without the path of a request or of the list,
// which gyrouter adds itself.
export function baseOf(text: string) {
  const said = text.trim(),
    scheme = /^[\w.-]+:\d+(\/|$)/.test(said) ? 'http://' : 'https://',
    address = !said || /^https?:/.test(said) ? said : scheme + said

  return address.replace(
    /(\/chat\/completions|\/(completions|responses|messages|models))?\/*(?=\?|$)/,
    ''
  )
}

// keyOf is a key without what came along when it was copied.
export function keyOf(text: string) {
  return text.replace(/^["'\s]*(Bearer\s+)?["'\s]*|["'\s]+$/gi, '')
}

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

export function cliOf({ command }: Credential) {
  return CLIS[command.split(' ')[0]!]
}

// fresh is the credential a preset starts.
export function fresh(p: Preset): Credential {
  return {
    ...newCredential(),
    name: unused(p.name, config.credentials),
    preset: p.name,
    method: p.method ?? 'http',
    apis: [...(p.apis ?? [])],
    baseURL: reached(p.baseURL ?? ''),
    ...(p.oauth && { auth: 'oauth', oauth: { ...p.oauth } }),
    headers: p.headers ?? '',
    driver: p.driver ?? '',
    command: p.command ?? '',
    ready: p.ready ?? '',
    extra: structuredClone(p.extra ?? {}),
    compat: { ...p.compat },
  }
}
