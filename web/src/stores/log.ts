import { reactive, shallowRef } from 'vue'
import { api } from '@/api/http'
import { fetchSums, type Sum } from '@/stores/analytics'
import { state, type Step } from '@/stores/state'

// One request as the log keeps it.
export type Request = {
  id: number
  ts: number // unix ms at arrival
  key: string // the key's id
  model: string // the model asked for
  served: string // the model that answered; another under a combo
  credential: string
  upstream: string
  api: string
  stream: boolean
  status: number
  error: string // the class of the failure, or 'unasked'; '' for none
  attempts: number
  trace: Step[]
  ttft: number // ms
  duration: number // ms
  input: number // uncached
  output: number
  cacheRead: number
  cacheWrite: number
  reasoning: number
  cost: number
  client: string // the address it came from; '' in rows from before that was kept
  speed: number // output tokens a second; 0 for none
}

// A request still being answered.
export type Running = Pick<Request, 'id' | 'ts' | 'key' | 'model' | 'api' | 'stream'>

// What a request carried, each way: from the client, to the upstream, and back.
export type Bodies = { request: string; sent: string; received: string; response: string }

type Outcome = 'ok' | 'failed' | 'fellback'

// How far back the log looks, in minutes.
export const WINDOWS = {
  '15m': 15,
  '1h': 60,
  '6h': 360,
  '24h': 1440,
  '7d': 7 * 1440,
  '30d': 30 * 1440,
}

// A window's trends are drawn in this many stretches.
export const STRETCHES = 30

const PAGE = 300 // rows, as many as the server hands out at a time

const first: { window: keyof typeof WINDOWS; outcome: Outcome | '' } = { window: '1h', outcome: '' }

export const log = reactive({
  ...first,
  key: '',
  model: '',
  credential: '',
  error: '', // a class of failure
  text: '',

  isOpen: false,
  isFitting: false, // an empty window gives way to one with requests in it
  isPaused: false,
  isReading: false, // the rows
  isSumming: false,
  failure: '', // why it could not be read
  hasOlder: false,
  from: 0, // where the sums start
})

export const rows = shallowRef<Request[]>([]),
  running = shallowRef<Running[]>([])

// The window by key, model and class of error, in stretches.
export const sums = shallowRef<Sum[]>([])

function since() {
  return Date.now() - WINDOWS[log.window] * 60_000
}

function picked(more: Record<string, number> = {}) {
  const { key, model, credential, error, outcome, text } = log
  const all = { from: since(), key, model, credential, error, outcome, text, ...more }
  const set = Object.entries(all).filter(([, v]) => v)

  return new URLSearchParams(set.map(([k, v]) => [k, String(v)]))
}

// An answer to filters changed since is not shown.
let rowsTurn = 0,
  sumsTurn = 0

let took = 0 // ms, to read the sums

// What was read before is of other filters.
function fail(e: unknown) {
  rowsTurn++
  sumsTurn++
  rows.value = sums.value = []

  const failure = (e as Error).message
  Object.assign(log, { isReading: false, isSumming: false, hasOlder: false, failure })
}

async function loadRows() {
  const turn = ++rowsTurn
  log.isReading = true

  try {
    const got = await api<Request[]>(`/requests?${picked()}`)
    if (turn !== rowsTurn) return

    const isShort = log.isFitting && !got.length && log.window !== '30d'
    log.isFitting = false
    if (isShort) return await widen(turn)

    rows.value = got
    Object.assign(log, { isReading: false, hasOlder: got.length === PAGE })
  } catch (e) {
    if (turn === rowsTurn) fail(e)
  }
}

// The page reads the log again as its window changes.
async function widen(turn: number) {
  const [last] = await api<Request[]>('/requests')
  if (turn !== rowsTurn) return

  const age = last ? (Date.now() - last.ts) / 60_000 : Infinity
  const names = Object.keys(WINDOWS) as (typeof log.window)[]
  const longer = names.slice(names.indexOf(log.window) + 1)
  log.window = longer.find(w => WINDOWS[w] > age) ?? '30d'
}

async function loadSums() {
  const turn = ++sumsTurn
  const began = Date.now(),
    from = since()
  const stretch = `${(WINDOWS[log.window] * 60) / STRETCHES}s`

  const only = { key: log.key, model: log.model, credential: log.credential }

  try {
    const got = await fetchSums(from, Date.now(), 'key,model,error', stretch, only)
    if (turn !== sumsTurn) return

    took = Date.now() - began
    sums.value = got
    Object.assign(log, { isSumming: false, from })
  } catch (e) {
    // Only brought up to date, they are still of these filters.
    if (turn === sumsTurn && log.isSumming) fail(e)
  }
}

// The rows show without waiting for the sums. Those are of every outcome, error and text, and
// stay as they are when only these change.
export function loadLog(isSummed = false) {
  log.failure = ''
  void loadRows()
  if (isSummed) return

  log.isSumming = true
  void loadSums()
}

export async function loadOlder() {
  const turn = rowsTurn,
    before = rows.value.at(-1)!.id
  const got = await api<Request[]>(`/requests?${picked({ before })}`)
  if (turn !== rowsTurn) return

  rows.value = [...rows.value, ...got]
  log.hasOlder = got.length === PAGE
}

// The one request with an id, wherever in the log it is.
export async function requestOf(id: string) {
  const [found] = await api<Request[]>(`/requests?id=${id}`)
  return found
}

// The request of the admin's own that began at a moment. One that has just ended takes a
// moment to be written.
export async function requestAt(began: number) {
  for (let tries = 0; tries < 3; tries++) {
    if (tries) await new Promise(done => setTimeout(done, 300))

    const [found] = await api<Request[]>(`/requests?key=admin&from=${began}&to=${began + 1}`)
    if (found) return found
  }

  throw new Error('The log no longer has it.')
}

// The bodies of a request, or none of them where nothing is kept.
export function bodiesOf(id: number) {
  return api<Partial<Bodies>>(`/requests/${id}`)
}

const OUTCOMES: Record<Outcome, (r: Request) => boolean> = {
  ok: r => !r.error,
  failed: r => r.error !== '' && r.error !== 'cancelled',
  fellback: r => !r.error && r.attempts > 1,
}

// The filters as the server applies them, for a row that arrives by itself.
function isPicked(r: Request) {
  const said = `${r.model} ${r.served} ${r.upstream} ${JSON.stringify(r.trace)}`.toLowerCase()

  if (log.key && r.key !== log.key) return false
  if (log.credential && r.credential !== log.credential) return false
  if (log.error && r.error !== log.error) return false
  if (log.model && r.model !== log.model && r.served !== log.model) return false
  if (log.outcome && !OUTCOMES[log.outcome](r)) return false
  return said.includes(log.text.toLowerCase())
}

// The running requests the filters let through. None has an outcome yet, nor a credential
// that answered.
export function pickedRunning() {
  if (log.outcome || log.credential || log.error) return []

  const { key, model } = log,
    text = log.text.toLowerCase()
  const isPicked = (r: Running) => (!key || r.key === key) && (!model || r.model === model)

  return running.value.filter(r => isPicked(r) && r.model.toLowerCase().includes(text))
}

let refresh = 0

// arrived is told of every request as it is logged.
export function arrived(e: MessageEvent<string>) {
  const r = JSON.parse(e.data) as Request
  if (!r.error) state.answered[`${r.credential}/${r.upstream}`] = new Date().toISOString()

  if (!log.isOpen || log.isPaused) return
  if (log.failure) return loadLog()

  // Its place is by when it began, as in what the server hands out. One that would come last is
  // among the older rows still to be fetched.
  if (isPicked(r)) {
    const all = [r, ...rows.value].sort((a, b) => b.ts - a.ts || b.id - a.id)
    if (!log.hasOlder || all.at(-1) !== r) rows.value = all
  }

  // The sums follow a moment later, once for however many arrived together, and the later the
  // longer they take.
  refresh ||= window.setTimeout(
    () => {
      refresh = 0
      void loadSums()
    },
    1500 + 10 * took
  )
}

export async function loadRunning() {
  running.value = await api<Running[]>('/running')
}

// moved is told what is running each time that changes.
export function moved(e: MessageEvent<string>) {
  running.value = JSON.parse(e.data) as Running[]
}

export function stop(id: number) {
  return api(`/running/${id}`, undefined, 'DELETE')
}

// The glyph a request ends with: answered, answered after falling back, failed, or left by
// its client.
export function ending(r: Request) {
  if (r.error === 'cancelled') return 'out'
  if (r.error) return 'failed'
  return r.attempts > 1 ? 'fell' : 'healthy'
}
