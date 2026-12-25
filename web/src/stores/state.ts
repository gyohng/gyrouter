import { computed, reactive, ref } from 'vue'
import { api } from '@/api/http'
import { cliOf } from '@/clis'
import { ago, due, span } from '@/format'
import {
  byName,
  config,
  credentialName,
  credentialOf,
  isParked,
  modelOf,
  talks,
} from '@/stores/config'
import type { Credential, Meta, Model, Settings, Target } from '@/stores/config'

// A target, or a whole credential, that the router is leaving alone.
export type Cooling = {
  key: string // "<credential>/<upstream model>", or a credential's id
  class: string
  message: string
  fails: number
  until: string // when it is next tried
  reset?: string // when the upstream said its limit lifts
}

// What a target taught by refusing a request.
export type Learned = {
  thinking?: string
  maxTokens?: string
  noDeveloper?: boolean
  systemFirst?: boolean
  shortCalls?: boolean
  byResponses?: boolean
  freeTools?: boolean
  thoughts?: boolean
  signed?: boolean
  oneSampler?: boolean
  drop?: string[]
  dropSaid?: string[]
  levels?: string[]
  maxOutput?: number
}

export type Step = {
  model: string
  id?: string // of the credential, where the log is new enough to have it
  credential: string
  upstream: string
  via?: string
  learned?: string[]
  skipped?: boolean // cooling down or busy, and not asked
  class?: string
  status?: number
  wait?: string
  ms: number
  note?: string
}

export type Trial = { status: number; answer: string; trace: Step[]; ms: number }

export type Listed = {
  id: string
  name?: string
  context?: number
  maxOutput?: number
  efforts?: string[]
  kind?: string
  input?: string[]
  output?: string[]
  reasoning?: boolean
  tools?: boolean
  price?: Partial<Meta['price']>
}

// The node on the tailnet, as the server last told it.
export type Tailnet = {
  state: string // off | starting | login | offline | approval | running | error
  name?: string // its MagicDNS name, once running
  ip?: string
  url?: string // where to approve it, while it waits to be
  https?: boolean
  funnel?: boolean
  error?: string
  kept?: boolean // off, it has an identity to come back with
}

export type Health = {
  state: 'healthy' | 'cooling' | 'failed' | 'busy' | 'out' | 'untried'
  text: string
  cooling?: Cooling
}

// A request still being answered.
export type Running = {
  id: number
  ts: number // unix ms at arrival
  key: string
  model: string
  api: string
  stream: boolean
  session: string // as the client names it: a chat of this page by its id
  credential: string // the one being asked now; '' before the first
  upstream: string
  isOver?: boolean
}

const learned: Record<string, Learned> = {}, // by "<credential>/<upstream model>/<dialect>"
  tailscale: Tailnet = { state: 'off' }

export const state = reactive({
  live: true, // until a connection fails
  version: '',
  started: 0,
  cooling: [] as Cooling[],
  running: [] as Running[], // the longest first
  answered: {} as Record<string, string>, // when each target last answered, by its key
  learned,
  sandbox: '', // what a credential's sandbox "auto" means on this machine
  boxes: [] as string[] | null, // the sandboxes that work on it
  lacking: [] as string[], // of sh, tmux, npm and curl, what is not on it
  tailscale,
  domains: [] as string[], // served over built-in TLS
  inDocker: false, // this machine is host.docker.internal
  logged: 0, // the id of the last request this page knows of
  unlogged: '', // why the requests since are not in the log; empty while they are
  chatted: 0, // how many times a chat was saved or deleted, here or elsewhere
})

// The time, for whatever counts down.
export const now = ref(Date.now())
setInterval(() => (now.value = Date.now()), 1000)

export async function loadState() {
  Object.assign(state, await api('/state'))
}

// What an instance that has not been asked anything lacks, as the button to press.
export const nextStep = computed(() => {
  if (!config.credentials.length) return { label: 'Add a credential', to: '/credentials?new' }
  if (!talks.value.length) return { label: 'Import models', to: '/models?import' }

  return { label: 'Ask in Chat', to: '/chat' }
})

// moved is told of a request as it begins, as each target is asked, and as it ends.
export function moved(r: Running) {
  const others = state.running.filter(o => o.id !== r.id)
  state.running = r.isOver ? others : [...others, r].sort((a, b) => a.id - b.id)
}

// setTailscale turns the node on or off, under a name, with or without Funnel; how that
// goes arrives by itself.
export function setTailscale(set: Settings['tailscale']) {
  return api('/tailscale', set, 'PUT')
}

// approveAgain asks for a new link, the last one having run out.
export function approveAgain() {
  return api('/tailscale/login', {})
}

export function forgetTailscale() {
  return api<{ heard: boolean }>('/tailscale', undefined, 'DELETE')
}

// Where the instance runs and what it keeps, sizes in bytes.
export type Cert = { name: string; by: 'ACME' | 'Tailscale'; until?: number }

export type Instance = {
  go: string
  dir: string
  config: number
  log: number
  rows: number
  certs: Cert[]
  listeners: { addr: string; serves: 'http' | 'https' | 'acme' }[]
}

export function instance() {
  return api<Instance>('/instance')
}

// reset ends the cooldown of a target, "<credential>/<upstream model>", or of a credential
// with every target on it.
export function reset(cooldown: string) {
  return api('/reset', { cooldown })
}

export function forget(learned: string) {
  return api('/reset', { learned })
}

// What a running request that no account has yet is doing, as its policy has it.
export const WAITS = 'waiting for a free account'

export type Tried = { model: string } | { credential: string; upstream: string }

// test asks even what is cooling down, when nothing else answers.
export function test(what: Tried) {
  return api<Trial>('/test', what)
}

export async function upstreamModels(credential: string) {
  const listed = await api<Listed[]>(`/credentials/${credential}/models`)
  return listed.sort((a, b) => byName(a.id, b.id))
}

// Whether the list did not come for want of the right key.
export function isKeyRefused(refusal: string) {
  return /answered 40[13]\b/.test(refusal)
}

// What comes from an address that leads to something else.
const ELSEWHERE = / sends on to http|a web page came in place of|is not a list of models$/

// Whether it did not come because the address leads nowhere, or a request so failed.
export function isAstray(refusal: string) {
  const NOWHERE =
    /(^|: )(nothing is listening at|there is no host named|\S+ does not (answer|speak https)$)/
  return NOWHERE.test(refusal) || ELSEWHERE.test(refusal)
}

export function upstreamModel(credential: string, name: string) {
  return api<Listed>(`/credentials/${credential}/model?name=${encodeURIComponent(name)}`)
}

// describe fills a model in with what is known of its upstream's. What is not known stays as
// it was, and so do a name and a kind already given, and the literals of the levels.
export function describe(m: Model, l: Listed) {
  const { meta, efforts } = m

  // Only the catalogue says what a model takes, and it leaves out what one cannot do.
  if (l.input) Object.assign(meta, { reasoning: false, tools: false })

  meta.name ||= l.name ?? ''
  meta.kind ||= l.kind ?? ''
  meta.context = l.context ?? meta.context
  meta.maxOutput = l.maxOutput ?? meta.maxOutput
  meta.input = l.input ?? meta.input
  meta.output = l.output ?? meta.output
  meta.reasoning = l.reasoning ?? (!!l.efforts || meta.reasoning)
  meta.tools = l.tools ?? meta.tools
  Object.assign(meta.price, l.price)

  if (!l.efforts) return

  const levels = l.efforts.map(e => [e, efforts[e] ?? e] as const)
  m.efforts = Object.fromEntries(levels)
  if (efforts.default && efforts.default in m.efforts) m.efforts.default = efforts.default
}

// A limit lifts on its own, so its target is cooling; anything else has failed.
export const LIMITS = ['quota', 'rate_limit', 'overloaded']

// What went wrong, in words; the glyph beside it already says cooling or failed.
const REASONS: Record<string, string> = {
  quota: 'Out of quota',
  rate_limit: 'Rate limited',
  overloaded: 'Overloaded',
  auth: 'Access refused',
  not_found: 'Model not offered', // it is not there, or not for this account
  server: 'Upstream error',
  network: 'Unreachable',
  request: 'Request refused',
  key_limit: 'Key limit reached',
  key_off: 'Key switched off',
  model_not_found: 'No such model',
  model_denied: 'Not for this key', // whose client is told there is no such model
  unasked: 'No account free', // every target cooling or busy
}

export const CLASSES = Object.keys(REASONS)

// A timeout of the policy ran out. While its target rests, more follows the words.
export const SILENT = / went silent(;|$)/

const ABSENT = / is not installed: /,
  CUT = / stopped short(;|$)/

// said: what it said of itself, where that is known
export function reason(kind: string, said = '') {
  if (ABSENT.test(said)) return 'Not installed'
  if (CUT.test(said)) return 'Answer broke off'
  return SILENT.test(said) ? 'Timed out' : (REASONS[kind] ?? kind)
}

// "<credential>/<upstream model>", or a whole credential
export function cooledName(key: string) {
  const [credential, ...model] = key.split('/')
  const whose = credentialName(credential!)

  return model.length ? `${whose} → ${model.join('/')}` : `${whose}, every model`
}

export function cooled(c: Cooling): Health {
  if (c.class === 'auth' && isSignedOut(credentialOf(c.key)))
    return { state: 'failed', text: 'Signed out', cooling: c }

  const tried = Date.parse(c.until),
    lifts = Date.parse(c.reset ?? c.until)
  const left = tried - now.value
  const next = left > 0 ? `next try in ${span(left)}` : 'tried again when its turn comes'
  // unless the next try is when it lifts
  const until = lifts > Math.max(now.value, tried + 60_000) ? ` until ${due(lifts)}` : ''

  return {
    state: LIMITS.includes(c.class) ? 'cooling' : 'failed',
    text: `${reason(c.class, c.message)}${until}, ${next}`,
    cooling: c,
  }
}

const isLimit = (c: Cooling) => LIMITS.includes(c.class)

export const liftsAt = (c: Cooling) => Date.parse(c.reset ?? c.until)

// The router keeps a limit until a request finds it lifted. One that has is no trouble, unless
// it is a quota nobody said the end of.
function isLifted(c: Cooling) {
  return isLimit(c) && (c.class !== 'quota' || !!c.reset) && liftsAt(c) <= now.value
}

// What is in trouble, with that first which will not heal by itself. The list stays the same one
// until something in it changes, or all that reads it would be worked out anew every second.
export const cooling = computed<Cooling[]>(old => {
  const isBefore = (a: Cooling, b: Cooling) => byName(cooledName(a.key), cooledName(b.key))
  const all = state.cooling.filter(c => !isLifted(c)).sort(isBefore),
    sorted = [...all.filter(c => !isLimit(c)), ...all.filter(isLimit)]

  const isSame = old?.length === sorted.length && sorted.every((c, i) => c === old[i])
  return isSame ? old : sorted
})

export const failures = computed(() => cooling.value.filter(c => !isLimit(c)).length)

// The models nobody answers for.
export const down = computed(() => [...new Set(cooling.value.flatMap(stranded))])

// How many targets are in trouble, and how many of them only wait for a limit to lift.
export const tally = computed(() => {
  const limited = cooling.value.length - failures.value
  const failing = failures.value && `${failures.value} failing`

  return [failing, limited && `${limited} cooling`].filter(Boolean).join(' · ')
})

// The same in a word, for where there is no room: the worst of it.
export const troubled = computed(() => {
  if (down.value.length) return `${down.value.length} down`
  return failures.value ? `${failures.value} failing` : tally.value
})

// What a credential in no trouble is doing, or its target: the limit is the account's, and what
// is in flight the target's own.
function working(credential: string, answeredAt: number, t?: Target): Health {
  const all = state.running.filter(r => r.credential === credential),
    own = t ? all.filter(r => isOf(t, `${credential}/${r.upstream}`)) : all,
    limit = credentialOf(credential)?.limit

  if (limit && all.length >= limit)
    return { state: 'busy', text: `Busy, ${all.length} of ${limit} in flight` }

  const now = own.length ? `, ${own.length} in flight` : ''
  if (!answeredAt) return { state: 'untried', text: `No answer yet${now}` }
  return { state: 'healthy', text: `Healthy${now}, answered ${when(answeredAt)}` }
}

// What is cooling down of a credential: all of it, or models it is asked for.
export function coolingOf(id: string) {
  return cooling.value.filter(c => c.key === id || c.key.startsWith(`${id}/`))
}

const isSignedOut = (c?: Credential) => c?.auth === 'oauth' && !c.oauth?.expires

export function credentialHealth(id: string): Health {
  const c = credentialOf(id)
  if (c?.parked) {
    const n = state.running.filter(r => r.credential === id).length
    return { state: 'out', text: n ? `Parked, ${n} still answering` : 'Parked' }
  }
  if (isSignedOut(c)) return { state: 'out', text: 'Signed out' }

  const all = coolingOf(id)
  const cooling = all.find(c => c.key === id) ?? all[0]

  if (cooling) return cooled(cooling)

  return working(id, lastAnswer(id))
}

// When a credential last answered, in unix ms, or 0.
export function lastAnswer(id: string) {
  return lastAnswers.value.get(id) ?? 0
}

// Gone through once for all credentials: every request answered changes it.
const lastAnswers = computed(() => {
  const last = new Map<string, number>()

  for (const [key, at] of Object.entries(state.answered)) {
    const id = key.split('/')[0]!
    last.set(id, Math.max(last.get(id) ?? 0, Date.parse(at)))
  }

  return last
})

// The account itself is shut out, and waiting will not help.
export function isRefused(t: Target, { state, cooling }: Health) {
  return !!t.credential && !isParked(t) && (cooling?.class === 'auth' || state === 'out')
}

// What puts right a credential that the upstream refused: a new key, or signing in again.
export function mending(id: string) {
  const c = credentialOf(id),
    to = `/credentials?id=${id}`

  if (c?.method === 'http' && c.auth !== 'oauth')
    return { label: 'Change the key', to: `${to}&key` }
  return { label: 'Sign in', to: `${to}&signin` }
}

// A credential's CLI is not on this machine, and its terminal knows how to install it.
export function isMissing(id: string, message: string) {
  const c = credentialOf(id)
  return !!c && !!cliOf(c) && message.startsWith(`${c.command.split(' ')[0]} is not installed`)
}

export function readdressing(id: string) {
  return { label: 'Change the address', to: `/credentials?id=${id}&address` }
}

export function isUnproxied(said: string) {
  return said.includes('the proxy does not work, ')
}

// Whether a CLI said that its login is missing or has run out.
const isLoginRefused = (said: string) =>
  /not (logged|signed) in|please sign in|sign in again|authentication required/i.test(said)

// amends is what puts right a credential that said this.
export function amends(id: string, said: string) {
  if (isKeyRefused(said) || isLoginRefused(said)) return mending(id)
  if (isMissing(id, said)) return installing(id)
  if (isUnproxied(said)) return { label: 'Change the proxy', to: `/credentials?id=${id}&proxy` }
  return isAstray(said) ? readdressing(id) : undefined
}

export function installing(id: string) {
  return { label: 'Install it', to: `/credentials?id=${id}&signin` }
}

// What puts right a target that waiting will not: its account, or the name it asks for.
export function remedy({ key, class: kind, message }: Cooling) {
  const id = key.split('/')[0]!
  if (isMissing(id, message)) return installing(id)
  if (kind === 'auth' && !ABSENT.test(message)) return mending(id)
  if (kind !== 'not_found') return

  const model = config.models.find(m => m.targets.some(t => `${t.credential}/${t.model}` === key))
  return (
    model && {
      label: 'Change the target',
      to: { path: '/models', query: { model: model.id, target: key } },
    }
  )
}

// What there is to put right about a target.
export function cure(t: Target, health: Health) {
  const known = health.cooling && remedy(health.cooling)
  return known ?? (isRefused(t, health) ? mending(t.credential!) : undefined)
}

// The first that is the case decides the glyph of a group.
const NOTABLE = ['failed', 'cooling', 'busy', 'healthy', 'untried'] as const

export function isReady({ state }: Health) {
  return state === 'healthy' || state === 'untried'
}

// isOf is whether a key, "<credential>/<upstream model>", is a target's. A request names the one
// of a family that it asked.
export function isOf(t: Target, key: string) {
  const [before, after] = `${t.credential}/${t.model}`.split('{effort}') as [string, string?]
  return after === undefined ? before === key : key.startsWith(before) && key.endsWith(after)
}

// Only a family has to be looked for among all there are.
function answeredAt(t: Target) {
  if (!t.model?.includes('{effort}')) {
    const at = state.answered[`${t.credential}/${t.model}`]
    return at ? Date.parse(at) : 0
  }

  const times = Object.entries(state.answered).filter(([key]) => isOf(t, key))
  return Math.max(0, ...times.map(([, time]) => Date.parse(time)))
}

export function targetHealth(t: Target): Health {
  if (t.parked) return { state: 'out', text: 'Parked' }
  if (isParked(t)) return { state: 'out', text: 'Its account is parked' }
  if (t.use) return modelHealth(modelOf(t.use)!)

  const key = `${t.credential}/${t.model}`
  const cools = cooling.value.find(c => c.key === t.credential || c.key === key)
  if (cools) return cooled(cools)
  if (isSignedOut(credentialOf(t.credential))) return { state: 'out', text: 'Signed out' }

  return working(t.credential!, answeredAt(t), t)
}

// Told by the minute: a list of models need not be gone through every second.
const minute = computed(() => now.value - (now.value % 60_000))

export function when(time: string | number) {
  const age = ago(minute.value - new Date(time).getTime())
  return age === 'now' ? 'just now' : `${age} ago`
}

// A model answers while one of its targets does; a parked one is not counted.
export function modelHealth(m: Model): Health {
  const targets = m.targets.filter(t => !isParked(t)).map(targetHealth)
  if (!targets.length) return { state: 'out', text: 'Every target is parked' }
  if (targets.length === 1) return targets[0]!

  const ready = targets.filter(isReady)
  const said = `${ready.length} of ${targets.length} targets ready`

  const first = ready.find(h => h.state === 'healthy') ?? ready[0] ?? targets[0]!
  return { state: first.state, text: said }
}

// What a model comes to ask in the end, through the models it uses.
export function leaves(m: Model): Health[] {
  const asked = m.targets.filter(t => !isParked(t))
  return asked.flatMap(t => (t.use ? leaves(modelOf(t.use)!) : [targetHealth(t)]))
}

// The models that a failing target, with their others, leaves nobody to ask for. A hidden one that
// others use is left out: they are named themselves.
export function stranded({ key }: Cooling) {
  function isMet(t: Target): boolean {
    if (isParked(t)) return false
    if (t.use) return modelOf(t.use)!.targets.some(isMet)
    return t.credential === key || `${t.credential}/${t.model}` === key
  }
  const isPart = (m: Model) =>
    m.hidden && config.models.some(o => o.targets.some(t => t.use === m.id))
  const isDown = (t: Target) => ['failed', 'cooling', 'out'].includes(targetHealth(t).state)

  return config.models.filter(m => m.targets.some(isMet) && m.targets.every(isDown) && !isPart(m))
}

export function folderHealth(models: Model[]) {
  const states = models.map(m => modelHealth(m).state)
  return NOTABLE.find(s => states.includes(s))
}
