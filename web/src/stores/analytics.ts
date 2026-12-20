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
}

const TOKENS = ['input', 'output', 'cacheRead', 'cacheWrite', 'reasoning'] as const
const ADDED = ['requests', 'errors', 'fellBack', 'cost', ...TOKENS] as const

// The log summed between two times, by columns and in stretches counted from the first.
export function fetchSums(from: number, to: number, by: string, bucket: string) {
  return api<Sum[]>(`/analytics?from=${from}&to=${to}&by=${by}&bucket=${bucket}`)
}

export function tokens(s: Sum) {
  return s.input + s.output + s.cacheRead + s.cacheWrite
}

function nothing(group: string[]): Sum {
  const counts = { requests: 0, errors: 0, fellBack: 0, cost: 0, ttft: 0, duration: 0 }
  const tokens = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, reasoning: 0 }

  return { group, t: 0, ...counts, ...tokens }
}

// total adds sums into one. A mean weighs as much as the requests behind it.
export function total(list: Sum[], group: string[] = []) {
  const all = nothing(group)
  let answered = 0

  for (const s of list) {
    const firsts = s.ttft ? s.requests - s.errors : 0

    for (const k of ADDED) all[k] += s[k]
    all.duration += s.duration * s.requests
    all.ttft += s.ttft * firsts
    answered += firsts
  }

  all.duration /= all.requests || 1
  all.ttft /= answered || 1
  return all
}

// split totals the sums that name gives the same word, the busiest group first.
export function split(list: Sum[], name: (s: Sum) => string) {
  const groups = [...Map.groupBy(list, name)].map(([group, of]) => total(of, [group]))
  return groups.sort((a, b) => b.requests - a.requests)
}
