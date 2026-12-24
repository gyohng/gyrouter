const MS: Record<string, number> = { ms: 1, s: 1000, m: 60_000, h: 3_600_000 }

// lasting is a duration as Go writes it, of one as a person does: "1 min 30 sec" → "1m30s"
export function lasting(text: string) {
  const plain = text.toLowerCase().replace(/\s/g, '').replace(/,/g, '.')
  return plain.replace(/(\d)(s|m|h)(ec(ond)?s?|in(ute)?s?|(ou)?rs?)(?=\d|$)/g, '$1$2')
}

// "1m30s" → 90000; NaN for what is no duration
export function millis(text: string) {
  const said = lasting(text)
  if (said === '0') return 0
  if (!/^(\d+(\.\d+)?(ms|s|m|h))+$/.test(said)) return NaN

  const parts = [...said.matchAll(/([\d.]+)(ms|s|m|h)/g)]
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
