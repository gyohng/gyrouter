import { reactive } from 'vue'
import { api } from '@/api/http'
import { attempt } from '@/attempt'
import { due, span } from '@/format'
import { isPast } from '@/pace'
import { config, placeOf, save, some, type Credential, type Tracker } from '@/stores/config'
import { credentialHealth, lastAnswer, now, when, type Health } from '@/stores/state'
import { DAY } from '@/timeline'

// One figure of an account: an amount used of a limit, or, with no limit, an amount by
// itself — a balance, or what was spent.
export type Quota = {
  name: string
  amount: number
  limit: number
  unit: string // % | tokens | requests | a currency
  resetAt?: number // unix ms
}

// What a tracker showed when it was last read.
export type Reading = {
  plan?: string
  quotas: Quota[]
  note?: string
  refused?: string // the account refuses for its quota where no figure shows it
  error?: string // why there is nothing to show
  at: number // unix ms
}

// Where a tracker reads from. One with a driver asks that vendor's CLI, the script asks a
// command of the operator's, and the rest ask an endpoint: one with a host, that vendor's.
type Kind = { value: string; label: string; driver?: string; host?: string }

const KINDS: Kind[] = [
  { value: 'headers', label: 'Rate-limit headers' },
  { value: 'openrouter', label: 'OpenRouter key', host: 'openrouter.ai' },
  { value: 'zai', label: 'Z.ai coding plan', host: 'z.ai' },
  { value: 'kimi', label: 'Kimi coding plan', host: 'kimi.ai' },
  { value: 'minimax', label: 'MiniMax coding plan', host: 'minimax.io' },
  { value: 'deepseek', label: 'DeepSeek balance', host: 'deepseek.com' },
  { value: 'moonshot', label: 'Moonshot balance', host: 'moonshot.ai' },
  { value: 'abliteration', label: 'abliteration.ai credits', host: 'abliteration.ai' },
  { value: 'grok', label: 'Grok subscription', host: 'grok.com' },
  { value: 'claude', label: 'Claude Code limits', driver: 'claude' },
  { value: 'codex', label: 'Codex limits', driver: 'codex' },
  { value: 'agy', label: 'Antigravity usage', driver: 'agy' },
  { value: 'url', label: 'Balance at a URL' },
  { value: 'script', label: 'Script' },
]

// The kinds that can read a credential: an endpoint's or its CLI's own, and a script
// either way.
export function kindsFor(c?: Credential) {
  const isAgy = c?.method === 'acp' && /^(\S*\/)?agy\b/.test(c.command),
    driver = isAgy ? 'agy' : c?.driver
  const reads = (k: Kind) => (k.driver ? k.driver === driver : c?.method === 'http')
  return KINDS.filter(k => k.value === 'script' || reads(k))
}

// The kind made for a credential: its CLI's or its vendor's own, or else the headers, which
// any endpoint may send.
export function kindFor(c?: Credential) {
  return ownKind(c) ?? kindsFor(c)[0]!.value
}

function ownKind(c?: Credential) {
  const url = placeOf(c?.baseURL ?? '')
  const host = URL.canParse(url) ? new URL(url).hostname : ''
  const isOwn = (k: Kind) => k.driver || (k.host && `.${host}`.endsWith(`.${k.host}`))

  return kindsFor(c).find(isOwn)?.value
}

// The credentials with a kind of their own that no tracker reads yet.
export function untracked() {
  const isTracked = (c: Credential) => config.trackers.some(t => t.credential === c.id)
  return config.credentials.filter(c => ownKind(c) && !isTracked(c))
}

// track starts to read a credential, with the kind made for it.
export function track(c: Credential) {
  const made = { id: '', name: `${c.name} limits`, credential: c.id, kind: kindFor(c) }
  return save('trackers', made)
}

// trackAll does so for each that is untracked, and reads them as they come.
export async function trackAll() {
  for (const c of untracked()) {
    const id = await track(c)
    void attempt(() => readAgain(id))
  }
}

// The names of those it would track, and which of them it asks where no documentation says so.
export function offered() {
  const all = untracked(),
    unofficial = all.filter(c => UNOFFICIAL.includes(kindFor(c))).map(c => c.name),
    names = some(all.map(c => c.name))

  if (!unofficial.length) return names
  return `${names}. For ${some(unofficial)} this asks undocumented endpoints`
}

// The numbers an address answers a credential with, and where they are in the answer.
export type Figure = { path: string; value: number }

export function figuresAt(credential: string, url: string) {
  return api<Figure[]>('/figures', { credential, url })
}

// These read what the answers passing through a credential state anyway, and ask nothing.
export const PASSING = ['headers', 'claude']

// These ask an endpoint outside the vendor's documentation, which can change without notice.
export const UNOFFICIAL = ['zai', 'kimi', 'minimax', 'grok']

const readings: Record<string, Reading> = {}, // by tracker
  reading: Record<string, boolean> = {} // the trackers being read now

export const quota = reactive({ readings, reading })

// Reading a tracker is content with what the server has from the last minute, and with a reading
// under way; readAgain asks its upstream now.
export async function readQuota(id: string) {
  if (!quota.reading[id]) await read(id, () => api<Reading>(`/quota/${id}`))
}

export function readAgain(id: string) {
  return read(id, () => api<Reading>(`/quota/${id}`, {}))
}

// rereadOf reads anew what is asked of a credential, whose account may be another now.
export function rereadOf(credential: string) {
  const isAsked = (t: Tracker) => t.credential === credential && !PASSING.includes(t.kind)
  for (const t of config.trackers.filter(isAsked)) void readAgain(t.id).catch(() => {})
}

// readWhen says how old the figures of a tracker are.
export function readWhen({ id, kind }: Tracker) {
  const last = quota.readings[id]
  if (!last) return quota.reading[id] ? 'reading…' : 'not read yet'
  if (!PASSING.includes(kind)) return `read ${when(last.at)}`

  return last.error ? 'nothing read' : `from an answer ${when(last.at)}`
}

// until says when something comes: more than a day away, by its date.
export function until(at: number) {
  const left = at - now.value
  return left > DAY ? due(at) : `in ${span(left)}`
}

// resets says when a limit starts over.
export function resets(at: number) {
  return `resets ${until(at)}`
}

// spentOf names the limits of a credential that are used up, and when they start over.
export function spentOf(credential = '') {
  const said = ({ name, resetAt }: Quota) => (resetAt ? `${name} (${resets(resetAt)})` : name)

  const spent = spentIn(credential)
  if (spent.length) return `Spent: ${spent.map(said).join(' · ')}`

  const isRefused = readingsOf(credential).some(r => r.refused && lastAnswer(credential) < r.at)
  return isRefused ? 'Out of quota when last read' : ''
}

// The same in a few words, for a menu: other limits of the account may not be spent.
export function spentNote(credential: string) {
  const [first, ...rest] = spentIn(credential)
  if (first) return rest.length ? `${rest.length + 1} limits spent` : `spent: ${first.name}`

  return spentOf(credential) && 'out of quota'
}

function readingsOf(credential: string) {
  const trackers = config.trackers.filter(t => t.credential === credential)
  return trackers.flatMap(t => quota.readings[t.id] ?? [])
}

function spentIn(credential: string) {
  const read = readingsOf(credential)
  return read.flatMap(r => r.quotas?.filter(q => isSpent(q, r.at, credential)) ?? [])
}

// accountHealth is how a credential is, where one that answers as far as is known, with a limit
// spent, is not called healthy.
export function accountHealth(id: string): Health {
  const health = credentialHealth(id)
  if (!['healthy', 'untried'].includes(health.state) || !spentOf(id)) return health

  const last = lastAnswer(id),
    what = spentIn(id).length ? 'Limit spent' : 'Out of quota'
  return { state: 'cooling', text: `${what}${last ? `, answered ${when(last)}` : ''}` }
}

// One that states no reset is spent until the account answers again.
function isSpent(q: Quota, at: number, credential: string) {
  const isUsedUp = q.limit > 0 && q.amount >= q.limit
  return isUsedUp && !isPast(q, at, now.value) && (!!q.resetAt || lastAnswer(credential) < at)
}

// told takes what answers passing through have just said.
export function told(readings: Record<string, Reading>) {
  Object.assign(quota.readings, readings)
}

const turns: Record<string, number> = {}

// Of two readings under way the later asked for counts, whichever comes first.
async function read(id: string, ask: () => Promise<Reading>) {
  const turn = (turns[id] = (turns[id] ?? 0) + 1)
  quota.reading[id] = true

  try {
    const got = await ask()
    if (turn === turns[id]) quota.readings[id] = got
  } finally {
    if (turn === turns[id]) quota.reading[id] = false
  }
}
