import { grouped } from '@/grouped'
import { api } from '@/api/http'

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
  ttft: number // mean ms, over the requests that were answered
  duration: number // mean ms
  speed: number // output tokens a second, over the time spent on them
}

const TOKENS = ['input', 'output', 'cacheRead', 'cacheWrite', 'reasoning'] as const
const ADDED = ['requests', 'errors', 'fellBack', 'cost', ...TOKENS] as const

// Which rows of the log to sum: one key, model or credential, or all of them.
export type Only = { key?: string; model?: string; credential?: string }

// The log summed between two times, by columns and in stretches counted from the first.
export function fetchSums(from: number, to: number, by: string, bucket: string, only: Only = {}) {
  const q = new URLSearchParams({ from: String(from), to: String(to), by, bucket })
  for (const [k, v] of Object.entries(only)) if (v) q.set(k, v)

  return api<Sum[]>(`/analytics?${q}`)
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

// The speed of the answers between two times that generated anything, oldest first: of every
// one, or of one in each so many.
export function fetchSpeeds(from: number, to: number, only: Only = {}) {
  const q = new URLSearchParams({ from: String(from), to: String(to) })
  for (const [k, v] of Object.entries(only)) if (v) q.set(k, v)

  return api<Speeds>(`/speeds?${q}`)
}

// What each key with tokens for a day has used of them, by its id.
export function fetchSpent() {
  return api<Record<string, number>>('/spent')
}

export function tokens(s: Sum) {
  return s.input + s.output + s.cacheRead + s.cacheWrite
}

function nothing(group: string[]): Sum {
  const counts = { requests: 0, errors: 0, fellBack: 0, cost: 0, ttft: 0, duration: 0, speed: 0 }
  const tokens = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, reasoning: 0 }

  return { group, t: 0, ...counts, ...tokens }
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
    all.duration += s.duration * s.requests
    all.ttft += s.ttft * firsts
    answered += firsts

    if (!s.speed) continue
    timed += s.output
    took += s.output / s.speed
  }

  all.duration /= all.requests || 1
  all.ttft /= answered || 1
  all.speed = took && timed / took
  return all
}

// split totals the sums that name gives the same word, the busiest group first.
export function split(list: Sum[], name: (s: Sum) => string) {
  const groups = [...grouped(list, name)].map(([group, of]) => total(of, [group]))
  return groups.sort((a, b) => b.requests - a.requests)
}
