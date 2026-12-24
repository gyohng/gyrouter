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

// 7400000 → "2h", and "now" for less than a minute
export function ago(ms: number) {
  return ms < 60_000 ? 'now' : span(ms).split(' ')[0]!
}

// 1 → "1 model", 3 → "3 models"
export function count(n: number, one: string, many = `${one}s`) {
  return `${whole(n)} ${n === 1 ? one : many}`
}

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })

// 200000 → "200k", 1000000 → "1M"
export function short(n?: number) {
  return n ? compact.format(n).replace('K', 'k') : '–'
}

// 1284 → "1,284"
export function whole(n: number) {
  return Math.round(n).toLocaleString('en')
}

// 480 → "0.5s": a length of time in seconds, or a dash for none
export function secs(ms: number, places = 1) {
  const least = 10 ** -places
  if (ms > 0 && ms / 1000 < least / 2) return `<${least.toFixed(places)}s`

  return ms ? `${(ms / 1000).toFixed(places)}s` : '–'
}

// 48.6 → "49", 1850.2 → "1,850": tokens a second, or a dash for none
export function rate(perSecond: number) {
  return perSecond ? whole(perSecond) : '–'
}

function fixed(n: number, places: number) {
  return n.toLocaleString('en', { minimumFractionDigits: places, maximumFractionDigits: places })
}

// 0.0727 → "0.0727": a cost in dollars, "<0.0001" for less than shows, or a dash for none
export function dollars(usd: number, places = 4) {
  const least = 10 ** -places
  if (usd > 0 && usd < least) return `<${least.toFixed(places)}`

  return usd ? fixed(usd, places) : '–'
}

// 5.619 → "$5.62", and "$0.0045" for less than a cent: what a stretch of time came to.
// Nothing is a dash: a model with no price set comes to that too, and is not free for it.
export function money(usd: number) {
  if (!usd) return '–'
  if (usd < 0.0001) return '<$0.0001'

  return `$${fixed(usd, usd < 0.01 ? 4 : 2)}`
}

// 17 of 1284 → "1.3%", and "<0.1%" for less than shows
export function share(part: number, all: number) {
  const percent = (part / (all || 1)) * 100
  return percent > 0 && percent < 0.05 ? '<0.1%' : `${percent.toFixed(1)}%`
}

// 0.075 → "0.075", 3 → "3.00": dollars for a million tokens
export function price(usd: number) {
  return usd.toLocaleString('en', { minimumFractionDigits: 2, maximumFractionDigits: 4 })
}

// 120 against 100 → "+20%", 88 → "−12%", and 420 → "×4.2"
export function against(now: number, was: number) {
  const times = now / was
  if (times >= 3) return `×${times < 10 ? times.toFixed(1) : whole(times)}`

  const percent = Math.round((times - 1) * 100)
  return percent < 0 ? `−${-percent}%` : `+${percent}%`
}

// 14336 → "14.0 KiB"
export function bytes(n: number) {
  const unit = Math.min(Math.floor(Math.log2(n || 1) / 10), 3)
  return `${(n / 1024 ** unit).toFixed(unit ? 1 : 0)} ${['B', 'KiB', 'MiB', 'GiB'][unit]}`
}

export function clock(time: string | number) {
  return new Date(time).toLocaleTimeString('en-GB')
}

// The time today, and the date with it on another day.
export function moment(time: number) {
  return isToday(time) ? clock(time) : due(time)
}

// The same for what is to come, which nobody needs to the second.
export function due(time: number) {
  const at = clock(time).slice(0, 5)
  return isToday(time) ? at : `${day(time)} ${at}`
}

function isToday(time: number) {
  return new Date(time).toDateString() === new Date().toDateString()
}

// "6 Dec"
export function day(time: number) {
  return new Date(time).toLocaleDateString('en-GB', { day: 'numeric', month: 'short' })
}

// A secret with only its ends showing.
export function masked(secret: string) {
  if (secret.length < 16) return '•'.repeat(secret.length)
  return `${secret.slice(0, 7)}••••••••${secret.slice(-4)}`
}
