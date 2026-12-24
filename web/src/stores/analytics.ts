import { count, money, share, short } from '@/format'
import { grouped } from '@/grouped'
import { api } from '@/api/http'
import type { Request } from '@/stores/log'
import { when } from '@/stores/state'
import type { Span } from '@/timeline'

// The traffic of one group in one stretch of time.
export type Sum = {
  group: string[] // one value for each column grouped by
  t: number // where the stretch starts, unix ms

  requests: number
  errors: number
  fellBack: number
  input: number
  output: number
  cacheRead: number
  cacheWrite: number
  reasoning: number
  cost: number
  uncosted: number // requests that used tokens, but had no price
  ttft: number // mean ms, over the requests that were answered
  duration: number // mean ms
  speed: number // output tokens a second, over the time spent on them
  last: number // when the last of them came, unix ms
}

const TOKENS = ['input', 'output', 'cacheRead', 'cacheWrite', 'reasoning'] as const
const ADDED = ['requests', 'errors', 'fellBack', 'cost', 'uncosted', ...TOKENS] as const

// Which rows of the log to sum: of one key, model or credential, with some words in them, or all.
export type Only = { key?: string; model?: string; credential?: string; text?: string }

// How the log is summed: over which time, in stretches of what size, grouped by what.
export type Cut = {
  span: Span
  by: ('key' | 'model' | 'credential' | 'client' | 'error' | 'served')[]
}

function query({ from, to }: Span, only: Only, until: number) {
  const { key, model, credential, text } = only
  const narrowed = { key, model, credential, text, from, to, until }
  const all = Object.entries(narrowed).filter(([, v]) => v)

  return new URLSearchParams(all.map(([k, v]) => [k, String(v)]))
}

// The log summed, up to a request.
export function fetchSums({ span, by }: Cut, only: Only, until: number) {
  const q = query(span, only, until)
  q.set('by', by.join())
  q.set('bucket', `${span.size / 1000}s`)

  return api<Sum[]>(`/analytics?${q}`)
}

// priceNow counts what models answered before they had a price at the one they have now.
export function priceNow(models: string[]) {
  return api('/price', { models })
}

// says is whether every word is in the text just as it is typed, as the server searches the log.
export function says(text: string, typed: string) {
  const said = text.toLowerCase()
  return typed
    .toLowerCase()
    .split(/\s+/)
    .every(w => said.includes(w))
}

export function isAmong(r: Request, { key, model, credential, text }: Only) {
  if (key && r.key !== key) return false
  if (credential && r.credential !== credential) return false
  if (model && r.model !== model && r.served !== model) return false
  if (!text) return true

  const names = `${r.model} ${r.served} ${r.upstream} ${r.client}`
  const trace = JSON.stringify(r.trace).replaceAll('\\"', '"')
  const said = text.replace(/^the upstream said: /, '') // to a client; the log leaves it out

  return says(`${names} ${trace}`, said)
}

function isWithin(r: Request, { from, to }: Span) {
  return r.ts >= from && r.ts < to
}

// added counts requests into sums, as the server would have.
export function added(sums: Sum[], rows: Request[], { span, by }: Cut, only: Only) {
  const news = rows.filter(r => isWithin(r, span) && isAmong(r, only))
  if (!news.length) return sums

  const place = (s: Sum) => [s.t, ...s.group].join('\n')
  const at = new Map(sums.map(s => [place(s), s]))

  for (const r of news) {
    const t = r.ts - ((r.ts - span.from) % span.size),
      group = by.map(column => r[column])

    const one: Sum = {
      ...r,
      group,
      t,
      requests: 1,
      last: r.ts,
      errors: r.error && r.error !== 'cancelled' ? 1 : 0,
      fellBack: !r.error && r.attempts > 1 ? 1 : 0,
      uncosted: !r.cost && prompt(r) + r.output ? 1 : 0,
    }

    const was = at.get(place(one))
    at.set(place(one), was ? { ...total([was, one], group), t } : one)
  }

  return [...at.values()]
}

// The speed of one answer, for drawing how speeds are spread.
export type Point = {
  ts: number
  key: string
  model: string // the model asked for
  served: string // the model that answered
  credential: string
  upstream: string
  client: string
  speed: number // output tokens a second
  ttft: number // ms
}

export type Speeds = { each: number; points: Point[] }

// The speed of the answers in a span that wrote anything, oldest first: of every one, or of
// one in each so many.
export function fetchSpeeds(span: Span, only: Only, until: number) {
  return api<Speeds>(`/speeds?${query(span, only, until)}`)
}

export function addedSpeeds({ each, points }: Speeds, rows: Request[], span: Span, only: Only) {
  const isNew = (r: Request) => r.output > 0 && r.id % each === 0
  const news = rows.filter(r => isNew(r) && isWithin(r, span) && isAmong(r, only))

  return { each, points: news.length ? [...points, ...news] : points }
}

// How many tokens each key has used today, by its id, and when the server's day ends.
export type Spent = { tokens: Record<string, number>; resets: number }

export function fetchSpent() {
  return api<Spent>('/spent')
}

// When each key, or each model, was last asked for, unix ms by its id.
export type Used = Record<string, number>

export function fetchUsed(by: 'keys' | 'models') {
  return api<Used>(`/used/${by}`)
}

// What to know before something is deleted: that somebody still asks for it.
export async function lastAsked(by: 'keys' | 'models', ids: string[]) {
  const used = await fetchUsed(by).catch((): Used => ({}))
  const last = Math.max(0, ...ids.map(id => used[id] ?? 0))
  return last ? ` Last used ${when(last)}.` : ''
}

// prompt is all that was sent: the input counts only what the cache had no part in.
export function prompt(s: Pick<Sum, 'input' | 'cacheRead' | 'cacheWrite'>) {
  return s.input + s.cacheRead + s.cacheWrite
}

export function tokens(s: Sum) {
  return prompt(s) + s.output
}

// All of a sum in words: "57 requests · 1.2M tokens · $0.42 · 1.8% failed", without what is none.
export function amounts(s: Sum) {
  const parts = [count(s.requests, 'request')]
  if (tokens(s)) parts.push(`${short(tokens(s))} tokens`)
  if (s.cost) parts.push(money(s.cost))
  if (s.errors) parts.push(`${share(s.errors, s.requests)} failed`)

  return parts.join(' · ')
}

function nothing(group: string[]): Sum {
  const counts = { requests: 0, errors: 0, fellBack: 0, cost: 0, uncosted: 0 }
  const means = { ttft: 0, duration: 0, speed: 0, last: 0 }
  const tokens = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, reasoning: 0 }

  return { group, t: 0, ...counts, ...means, ...tokens }
}

// total adds sums into one. A mean weighs as much as the requests behind it; a speed is
// the tokens over the time they took.
export function total(list: Sum[], group: string[] = []) {
  const all = nothing(group)
  let answered = 0,
    timed = 0,
    took = 0

  for (const s of list) {
    const firsts = s.ttft ? s.requests - s.errors : 0

    for (const k of ADDED) all[k] += s[k]
    all.last = Math.max(all.last, s.last)
    all.duration += s.duration * (s.requests - s.errors)
    all.ttft += s.ttft * firsts
    answered += firsts

    if (!s.speed) continue
    timed += s.output
    took += s.output / s.speed
  }

  all.duration /= all.requests - all.errors || 1
  all.ttft /= answered || 1
  all.speed = took && timed / took
  return all
}

// split totals the sums that name gives the same word, the busiest group first.
export function split(list: Sum[], name: (s: Sum) => string) {
  const groups = [...grouped(list, name)].map(([group, of]) => total(of, [group]))
  return groups.sort((a, b) => b.requests - a.requests)
}
