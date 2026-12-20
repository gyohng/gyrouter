const UNITS = [
  ['d', 86400],
  ['h', 3600],
  ['m', 60],
  ['s', 1],
] as const

// 252000 → "4m 12s": a length of time in its two largest units.
export function span(ms: number) {
  let s = Math.max(Math.round(ms / 1000), 0)
  const said: string[] = []

  for (const [unit, size] of UNITS) {
    const n = Math.floor(s / size)
    s -= n * size

    if (n && said.length < 2) said.push(`${n}${unit}`)
  }

  return said.join(' ') || '0s'
}

// 1 → "1 model", 3 → "3 models"
export function count(n: number, one: string, many = `${one}s`) {
  return `${n} ${n === 1 ? one : many}`
}

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })

// 200000 → "200k", 1000000 → "1M"
export function short(n?: number) {
  return n ? compact.format(n).replace('K', 'k') : '–'
}

export function clock(time: string | number) {
  return new Date(time).toLocaleTimeString('en-GB')
}

// A secret with only its ends showing.
export function masked(secret: string) {
  if (secret.length < 16) return '•'.repeat(secret.length)
  return `${secret.slice(0, 7)}••••••••${secret.slice(-4)}`
}
