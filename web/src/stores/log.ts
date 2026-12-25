import { reactive, shallowRef } from 'vue'
import { api } from '@/api/http'
import { added, fetchSums, isAmong, says, type Cut, type Sum } from '@/stores/analytics'
import { caughtUp } from '@/stores/arrivals'
import { LIMITS, now, state, type Running, type Step } from '@/stores/state'
import { DAY, HOUR, RANGES, spanOf, type Range, type Span } from '@/timeline'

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
  error: string // the class of the failure, or what kept it from an upstream; '' for none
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

// culprit is the account to look at where a request found none free: rather one that will not
// come back by itself.
export function culprit(r: Request) {
  if (r.error !== 'unasked') return

  const away = r.trace.filter(s => s.skipped && s.class)
  return away.find(s => !LIMITS.includes(s.class!)) ?? away[0]
}

// noteOf is what was said when a request failed that way.
export function noteOf(r: Request, kind = r.error) {
  return r.trace.findLast(s => s.class === kind)?.note
}

// What a request carried, each way: from the client, to the upstream, and back.
export type Bodies = { request: string; sent: string; received: string; response: string }

type Outcome = 'ok' | 'failed' | 'fellback'

// How far back the log looks, by the stretch its trends are drawn in: thirty of them, or the days
// Analytics counts.
export const WINDOWS = {
  '15m': HOUR / 120,
  '1h': HOUR / 30,
  '6h': HOUR / 5,
  '24h': HOUR,
  '7d': DAY / 4,
  '30d': DAY,
}

type Window = keyof typeof WINDOWS

const PAGE = 300 // rows, as many as the server hands out at a time

const first: { window: Window; outcome: Outcome | '' } = { window: '1h', outcome: '' }

export const log = reactive({
  ...first,
  key: '',
  model: '',
  credential: '',
  error: '', // a class of failure
  text: '',
  span: '', // from-to in unix ms: a stretch of time to keep to, in place of the window

  isHeld: false, // for a mouse that is on its way to a row
  isAway: false, // the top of the list is not in sight
  isFitting: false, // an empty window gives way to one with requests in it
  isPaused: false,
  isReading: false, // the rows
  isSumming: false,
  failure: '', // why it could not be read
  hasOlder: false,
  stuck: '', // why older ones could not be read; it is not tried again by itself
  read: 0, // the last request there was when the rows were read: a later one has just landed

  // What the window comes to: it moves on with the time.
  from: 0,
  to: 0,
  size: 1, // of a stretch
  at: 0, // the time it is there
})

export const rows = shallowRef<Request[]>([])

// The window by key, model and class of error, in stretches.
export const sums = shallowRef<Sum[]>([])

export function fixed() {
  const [from = 0, to = 0] = log.span.split('-').map(Number)
  return to > from ? { from, to } : undefined
}

// How long a time the log shows, in ms.
export function reach() {
  return log.to - log.from
}

// How many stretches have begun: today's last hours have not.
export function begun() {
  return Math.floor((Math.min(log.at, log.to - 1) - log.from) / log.size) + 1
}

// The last stretch is the one it is now.
function open(window: Window): Span {
  const size = WINDOWS[window]
  if (window in RANGES) return { ...spanOf(window as Range), size }

  return { from: now.value - 29 * size, to: now.value + size, size }
}

function cut(): Cut {
  const { from, to, size } = log
  return { span: { from, to, size }, by: ['key', 'model', 'error'] }
}

function picked(more: Record<string, number> = {}) {
  const { key, model, credential, error, outcome, text, from } = log
  const all = { from, to: fixed()?.to, key, model, credential, error, outcome, text, ...more }
  const set = Object.entries(all).filter(([, v]) => v)

  return new URLSearchParams(set.map(([k, v]) => [k, String(v)]))
}

// What arrived while the rows were held still.
let held: Request[] = []

// An answer to filters changed since is not shown.
let rowsTurn = 0,
  sumsTurn = 0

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
  held = []
  log.isReading = true
  log.stuck = ''

  try {
    const [got, more] = await caughtUp(until => {
      return api<Request[]>(`/requests?${picked({ until })}`)
    })
    if (turn !== rowsTurn) return

    const isShort = log.isFitting && !got.length && !more.length && log.window !== '30d'
    log.isFitting = false
    if (isShort) return await widen(turn)

    rows.value = got.filter(r => r.ts >= log.from) // it may have moved on meanwhile
    Object.assign(log, { isReading: false, hasOlder: got.length === PAGE, read: state.logged })
    held = []
    place(more)
  } catch (e) {
    if (turn === rowsTurn) fail(e)
  }
}

// The page reads the log again as its window changes.
async function widen(turn: number) {
  const [last] = await api<Request[]>('/requests')
  if (turn !== rowsTurn) return

  const names = Object.keys(WINDOWS) as Window[]
  const longer = names.slice(names.indexOf(log.window) + 1)
  log.isFitting = true
  log.window = longer.find(w => last && last.ts >= open(w).from) ?? '30d'
}

async function loadSums() {
  const turn = ++sumsTurn,
    now = cut(),
    { key, model, credential, text } = log
  const only = { key, model, credential, text }

  try {
    const [got, more] = await caughtUp(until => fetchSums(now, only, until))
    if (turn !== sumsTurn) return

    sums.value = added(got, more, now, only)
    log.isSumming = false
  } catch (e) {
    if (turn === sumsTurn) fail(e)
  }
}

// The rows show without waiting for the sums. Those are of every outcome and error, and stay
// as they are when only these change.
export function loadLog(isSummed = false) {
  log.failure = ''
  if (!isSummed) {
    const span = fixed()
    const size = span && (span.to - span.from) / 30
    Object.assign(log, span ? { ...span, size } : open(log.window), { at: now.value })
  }

  void loadRows()
  if (isSummed) return

  log.isSumming = true
  void loadSums()
}

// The turn whose older rows are being fetched: they go after the last row, which has to stay.
let olderTurn = 0

export async function loadOlder() {
  const turn = rowsTurn,
    before = rows.value.at(-1)!.id

  olderTurn = turn
  try {
    const got = await api<Request[]>(`/requests?${picked({ before })}`)
    if (turn !== rowsTurn) return

    rows.value = [...rows.value, ...got]
    log.hasOlder = got.length === PAGE
  } catch (e) {
    if (turn === rowsTurn) log.stuck = (e as Error).message
  } finally {
    if (olderTurn === turn) olderTurn = 0
  }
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
  if (!isAmong(r, log)) return false
  if (log.error && r.error !== log.error) return false
  return !log.outcome || OUTCOMES[log.outcome](r)
}

// The running requests the filters let through. None has an outcome yet.
export function pickedRunning() {
  if (log.outcome || log.error) return []

  const { key, model, credential } = log,
    span = fixed()

  const isPicked = (r: Running) =>
    (!key || r.key === key) &&
    (!model || r.model === model) &&
    (!credential || r.credential === credential) &&
    (!span || (r.ts >= span.from && r.ts < span.to))

  return state.running.filter(r => isPicked(r) && says(r.model, log.text))
}

// place puts requests among the rows by when they began, as the server does. One that would
// come after the last is among the older rows still to be fetched.
function place(more: Request[]) {
  const last = (log.hasOlder && rows.value.at(-1)?.ts) || log.from,
    end = fixed()?.to ?? Infinity
  const ours = more.filter(r => r.ts >= last && r.ts < end && isPicked(r))
  if (!ours.length) return

  rows.value = [...ours, ...rows.value].sort((a, b) => b.ts - a.ts || b.id - a.id)
}

// take puts what arrived among the rows. They push out as many at the end, which are there to be
// fetched again: a list that only grew would be drawn slower and slower.
function take(more: Request[]) {
  const most = Math.max(rows.value.length, PAGE)
  if (pickedRunning().length > 4) log.read = state.logged // in a rush, none stands out

  place(more)
  if (rows.value.length > most && olderTurn !== rowsTurn) {
    rows.value = rows.value.slice(0, most)
    log.hasOlder = true
  }
}

// hold keeps the rows where they are while a mouse goes for one.
export function hold(isHeld: boolean) {
  if (isHeld === log.isHeld) return
  log.isHeld = isHeld

  const more = held
  held = []
  if (more.length && !log.isAway) take(more)
}

// Far down the list nothing is put in: it is read anew on the way back.
export function goAway(isAway: boolean) {
  if (isAway === log.isAway) return
  log.isAway = isAway

  if (!isAway && !log.isPaused) void loadRows()
}

// arrived keeps the log up with the requests that have just been logged.
export function arrived(more: Request[]) {
  if (log.isPaused) return
  if (log.failure) return loadLog()

  moveOn()
  if (log.isHeld) held.push(...more)
  else if (!log.isAway) take(more)

  sums.value = added(sums.value, more, cut(), log)
}

// moveOn has the window start later by as many stretches as have passed. One of whole hours or days
// is summed anew: what was being read may be of the one before.
export function moveOn() {
  if (log.isPaused || !state.live) return

  log.at = now.value
  const passed = Math.ceil((Date.now() - log.to) / log.size)
  if (passed <= 0 || fixed()) return

  if (log.window in RANGES) {
    // The clock here is about to tick.
    if (now.value < log.to) return

    Object.assign(log, open(log.window))
    void loadSums()
  } else {
    log.from += passed * log.size
    log.to += passed * log.size
  }

  sums.value = sums.value.filter(s => s.t >= log.from)

  const left = rows.value.filter(r => r.ts >= log.from)
  if (left.length === rows.value.length) return
  rows.value = left
  log.hasOlder = false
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
