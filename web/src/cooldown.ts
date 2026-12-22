const MS: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000 }

// "1m30s" → 90000, as Go writes durations; NaN for anything else
export function millis(text: string) {
  if (text === '0') return 0
  if (!/^(\d+(\.\d+)?(ms|s|m|h))+$/.test(text)) return NaN

  const parts = [...text.matchAll(/([\d.]+)(ms|s|m|h)/g)]
  return parts.reduce((sum, [, n, unit]) => sum + Number(n) * MS[unit!]!, 0)
}

// How long a target that keeps failing is left alone each time: the backoff, doubled by every
// failure, up to the probe interval. No backoff is no wait at all.
export function waits(backoff: number, probe: number) {
  if (!backoff) return [0]

  const all: number[] = []
  for (let w = backoff; w < probe && all.length < 16; w *= 2) all.push(w)

  return [...all, probe]
}
