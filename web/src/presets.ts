import {
  config,
  newCredential,
  placeOf,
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
        baseURL: 'https://api.kimi.ai/coding/v1',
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
        says: 'streams',
        method: 'acp',
        driver: 'codex',
        command: 'codex app-server',
      },
      {
        name: 'Codex exec',
        also: 'gpt chatgpt plus',
        says: 'cli · whole answers',
        method: 'cli',
        driver: 'codex',
        command: 'codex',
      },
      { name: 'Antigravity', also: 'google', says: 'acp', method: 'acp', command: 'agy acp' },
      {
        name: 'Antigravity exec',
        also: 'google',
        says: 'cli · telemetry stays on',
        method: 'cli',
        driver: 'agy',
        command: 'agy',
      },
      { name: 'Grok Build', says: 'cli', method: 'cli', driver: 'grok', command: 'grok' },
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
      { name: 'Terminal', says: 'tmux · a TUI', method: 'tmux', ready: '^>+$' },
    ],
  },
]

// known is the preset for the endpoint a credential points at, where its quirks are not yet the
// preset's. One host may speak other dialects elsewhere, with quirks of their own.
export function known({ baseURL, apis, compat }: Credential) {
  if (!URL.canParse(baseURL)) return

  const { host } = new URL(placeOf(baseURL))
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

// isHost is for a bare one, which may be a preset's name as well, as z.ai is.
export function isHost(text: string) {
  return /^[\w-]+(\.[\w-]+)*\.[a-z]{2,}$/.test(text)
}

export function ownerOf(key: string) {
  return groups.flatMap(g => g.presets).find(p => p.keys?.test(key))
}

// A key that was found in a text, with whose it is, if known, and where, if it is told to go
// elsewhere than its vendor.
export type Found = { key: string; preset: Preset | undefined; baseURL?: string }

// keysIn finds the vendors' keys in an .env, or in a list of keys: whose each is, by its looks or
// else by the name of its variable. Many vendors' begin with sk- alone: one of those may be left
// without its preset, to be asked about.
export function keysIn(text: string): Found[] {
  const env = envOf(text),
    line = /^(?:([a-z]+)_(?:\w+_)?(?:KEY|TOKEN)(?:_?\d+)?=)?["']?([\w.-]+)["';,]*(?:\s+#.*)?$/gim,
    found = new Map([...env.matchAll(line)].map(([, vendor, key]) => [key!, vendor])),
    all = groups.flatMap(g => g.presets)

  return [...found].flatMap(([key, vendor = '']): Found[] => {
    const owner = ownerOf(key)
    if (!isKey(key) || (owner && !owner.apis)) return []

    const url =
        vendor && new RegExp(`^${vendor}_(?:\\w+_)?(?:URL|BASE|HOST)=(\\S+)`, 'im').exec(env),
      there = url ? fromURL(url[1]!) : undefined
    if (there) {
      return [{ key, preset: all.find(p => p.name === there.preset), baseURL: there.baseURL }]
    }

    // AI_API_KEY is anyone's, not that of "google ai studio".
    const isNamed = (p: Preset) =>
      vendor.length > 2 &&
      `${p.name} ${p.also}`.toLowerCase().split(' ').includes(vendor.toLowerCase())
    const preset = owner ?? groups[0]!.presets.find(p => isNamed(p) && !p.oauth)

    return preset || /^sk-/.test(key) ? [{ key, preset }] : []
  })
}

// madeOf is the credential that a key of a known vendor or address starts.
export function madeOf({ key, preset, baseURL }: Found): Credential {
  return { ...(baseURL ? fromURL(baseURL)! : fresh(preset!)), key }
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

// hostOf is what a server is called until it is given a name.
export function hostOf(url: string) {
  if (!URL.canParse(url)) return ''

  const { hostname } = new URL(url)
  return hostname === 'localhost' || HERE.test(hostname) ? 'Local' : hostname
}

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
  const said = bared(text)
  if (/\s/.test(said)) return fromExample(text)

  let address = said
  if (/^[\w.-]+:\d+(\/|$)/.test(said)) address = `http://${said}`
  else if (/^[\w-]+(\.[\w-]+)+\//.test(said)) address = `https://${said}`

  if (!/^https?:/.test(address) || !URL.canParse(address)) return

  const { origin, hostname, pathname, search } = new URL(address),
    asLocal = (url: string) => (HERE.test(hostname) ? url.replace(hostname, 'localhost') : url),
    root = pathname.replace(/(\/models|\/embeddings)?\/*$/, ''),
    path = root.replace(/\/anthropic$/, '$&/v1'), // Claude Code adds that itself
    [api, end = ''] = Object.entries(REQUESTS).find(([, end]) => path.endsWith(end)) ?? [],
    baseURL = origin + (pathname === '/' ? '/v1' : path.slice(0, path.length - end.length))

  const all = groups.flatMap(g => g.presets),
    preset = all
      .filter(p => p.baseURL && !p.oauth && (!api || p.apis!.includes(api)))
      .find(p => {
        const known = p.baseURL!,
          place = (url: string) => placeOf(asLocal(url))
        const isWhole = path.length > end.length
        return isWhole ? known === place(baseURL) : new URL(known).origin === place(origin)
      })

  // at the host that was given, which may be another of the preset's
  if (preset) {
    return { ...fresh(preset), baseURL: reached(origin + new URL(preset.baseURL!).pathname) }
  }

  return {
    ...fresh(all.find(p => p.baseURL === '')!),
    name: unused(hostOf(address), config.credentials),
    apis: [api ?? (path.includes('/anthropic') ? 'messages' : 'chat')],
    baseURL: reached(baseURL) + (search.startsWith('?api-version=') ? search : ''), // Azure's
  }
}

// In a vendor's example: an address that is called or named as the URL, or any beside a key; and a
// key by its name, or alone on its line. A key has a digit, which YOUR_API_KEY_GOES_HERE has not.
// The token of a Claude subscription is for its CLI alone.
const CALLED = /https?:\/\/[^\s"'`\\]+\/(completions|responses|messages)\b(\?[^\s"'`\\]+)?/,
  NAMED = /(?<=url["']?\s*[:=]\s*["']?)https?:\/\/[^\s"'`\\,;]+/i,
  ANY = /https?:\/\/[^\s"'`\\,;]+/,
  KEY =
    /(?:bearer\s+|(?:key|token)["']?\s*[:=]\s*["']?|^\s*(?=[\w.-]+\s*$))(?=[\w.-]*\d)(?!sk-ant-oat)([\w.-]{20,})/im

// fromExample is the credential of a curl command, a few lines of code or an .env.
function fromExample(text: string): Credential | undefined {
  // In an .env the names tell what belongs together: an APP_URL is not where a key goes.
  const [own] = /^(export\s+)?\w+=/m.test(text) ? keysIn(text) : []
  if (own?.preset) return madeOf(own)

  const key = KEY.exec(text)?.[1] ?? '',
    [address] = CALLED.exec(text) ?? NAMED.exec(text) ?? ((key && ANY.exec(text)) || []),
    c = address ? fromURL(address) : undefined

  const isAzure = /(?<!x-)api-key["']?:/i.test(text)
  return c && { ...c, key, ...(isAzure && { headers: 'api-key: {key}\nAuthorization:' }) }
}

// modelIn is the model an example asks for.
export function modelIn(text: string) {
  return /\bmodel["']?\s*[:=]\s*["']([^"'\s]+)["']/.exec(text)?.[1] ?? ''
}

// bared is an address without what came along when it was copied: the variable it was in, quotes,
// and a comma.
function bared(text: string) {
  return text
    .replace(/^\s*(export\s+)?\w+\s*=\s*(?=["'“‘]?https?:)/i, '')
    .replace(/^["'“”‘’\s]+|["'“”‘’\s,;]+$/g, '')
}

// baseOf is a base URL as it was meant: whole, and without the path of a request or of the list,
// which gyrouter adds itself.
export function baseOf(text: string) {
  const said = bared(text),
    scheme = /^[\w.-]+:\d+(\/|$)/.test(said) ? 'http://' : 'https://',
    address = !said || said.includes('://') ? said : scheme + said

  return address.replace(
    /(\/chat\/completions|\/(completions|responses|messages|models))?\/*(?=\?|$)/,
    ''
  )
}

// keyOf is a key without what came along when it was copied: the variable or the header it was
// in, and quotes.
export function keyOf(text: string) {
  return text
    .replace(/^\s*(export\s+)?\w*(KEY|TOKEN)=(?=[^=\s])/i, '')
    .replace(/^["'“”‘’\s]*((Authorization|x-api-key):\s*)?(Bearer\s+)?["'“”‘’\s]*/i, '')
    .replace(/["'“”‘’\s]+$/, '')
}

// envOf is an environment as a process takes it, of lines that a shell would.
export function envOf(text: string) {
  return text
    .replace(/;[ \t]*(?=export\s)/g, '\n')
    .replace(/^[ \t]*(export\s+|set\s+|\$env:)(?=\w+[ \t]*=)/gim, '')
    .replace(/^(\w+)[ \t]*=[ \t]*(["'])(.*)\2[ \t]*$/gm, '$1=$3')
}

// headersOf takes headers as they stand in a curl command or in JSON, too.
export function headersOf(text: string) {
  const plain = (line: string) =>
    line
      .replace(/^\s*(-H|--header)\s*/, '')
      .replace(/[\s,\\]+$/, '')
      .replace(/^(["'])([\w-]+)\1\s*:\s*(["'])(.*)\3$/, '$2: $4')
      .replace(/^(["'])(.*)\1$/, '$2')

  const isCopied = (line: string) => /^\s*(-H|--header|["'])/.test(line)
  return text
    .split('\n')
    .map(line => (isCopied(line) ? plain(line) : line))
    .join('\n')
}

// The variable Claude Code takes the token of its setup-token from.
export const TOKEN = 'CLAUDE_CODE_OAUTH_TOKEN'

// canRun tells whether this machine has what a preset's process is started with. The slim image has
// nothing to start one with.
export function canRun({ method }: Preset) {
  if (!method) return true
  return !state.lacking.includes('sh') && !(method === 'tmux' && state.lacking.includes('tmux'))
}

// fresh is the credential a preset starts.
export function fresh(p: Preset): Credential {
  return {
    ...newCredential(),
    name: p.baseURL === '' ? '' : unused(p.name, config.credentials), // one of any address goes by it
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
