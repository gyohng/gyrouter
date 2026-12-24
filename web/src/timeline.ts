import { computed } from 'vue'
import { now, state } from '@/stores/state'

// Where the clocks change, a day is an hour shorter or longer than DAY.
export const HOUR = 3_600_000,
  DAY = 24 * HOUR

export const RANGES = {
  today: 'Today',
  '24h': '24h',
  '7d': '7d',
  '30d': '30d',
  month: 'Month',
  custom: 'Custom',
}

export type Range = keyof typeof RANGES

// A range as times, and the length of a stretch of it.
export type Span = { from: number; to: number; size: number }

// One stretch of a span: where it starts, what it is called, and its label on an axis.
export type Stretch = { t: number; title: string; tick: string }

const day = new Intl.DateTimeFormat('en-GB', { month: 'short', day: 'numeric' }),
  weekday = new Intl.DateTimeFormat('en-GB', { weekday: 'short', month: 'short', day: 'numeric' }),
  clock = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' })

// The quarter of an hour it is: in any time zone, hours and days begin with one. It stands still
// while the server is away, when nothing on show could be read anew.
const QUARTER = HOUR / 4
export const quarter = computed<number>(was =>
  state.live || !was ? now.value - (now.value % QUARTER) : was
)

// A day begins at this browser's midnight; custom dates are both taken whole. The others end
// with the stretch it is now, and move on with the time.
export function spanOf(range: Range, custom = { from: '', to: '' }): Span {
  const at = quarter.value // read for custom dates too: what today is compared with moves on

  if (range === 'custom') {
    // The end comes to be before the start while both are being changed, and a year that is
    // being typed is 0002 at first: no date yet.
    const end = custom.to < custom.from ? custom.from : custom.to
    const from = custom.from < '2000' ? NaN : new Date(`${custom.from}T00:00`).getTime(),
      last = new Date(`${end}T00:00`),
      to = last.setDate(last.getDate() + 1)

    return dated(from, to)
  }

  const midnight = new Date(at).setHours(0, 0, 0, 0),
    next = new Date(at).setHours(24, 0, 0, 0),
    hour = at - new Date(at).getMinutes() * 60_000 // where the reader is

  if (range === '24h') return { from: hour - 23 * HOUR, to: hour + HOUR, size: HOUR }
  if (range === '7d') return { from: midnight - 6 * DAY, to: next, size: DAY }
  if (range === '30d') return { from: midnight - 29 * DAY, to: next, size: DAY }
  if (range === 'month') return dated(new Date(midnight).setDate(1), next)

  const hours = Math.floor((at - midnight) / HOUR) + 1
  return { from: midnight, to: midnight + hours * HOUR, size: HOUR }
}

// A day or two are told by the hour.
function dated(from: number, to: number): Span {
  return { from, to, size: to - from > 2 * DAY + HOUR ? DAY : HOUR }
}

// As much of the time before a span as has passed of the span itself, starting as many whole
// days earlier. A month is held against the one before it, from its first.
export function before({ from, to }: Span, isMonth = false): Span {
  const passed = Math.max(Math.min(Date.now(), to) - from, 0)

  if (isMonth) {
    const first = new Date(from).setMonth(new Date(from).getMonth() - 1)
    return { from: first, to: Math.min(first + passed, from), size: from - first }
  }

  const back = Math.max(Math.ceil((to - from - HOUR) / DAY), 1) * DAY
  return { from: from - back, to: from - back + passed, size: back }
}

export function stretches(span: Span): Stretch[] {
  const { from, to, size } = span

  return Array.from({ length: Math.ceil((to - from) / size) }, (_, i) => {
    const t = from + i * size
    const mid = middle(t, span)
    return { t, title: title(mid, size), tick: tick(mid, i, span) }
  })
}

// middle tells what day or hour a stretch is of: after the clocks change, one of a day begins
// an hour before midnight, or after it.
export function middle(t: number, { to, size }: Span) {
  return Math.min(t + size / 2, to - 1)
}

function title(t: number, size: number) {
  const hour = `${String(new Date(t).getHours()).padStart(2, '0')}:00`
  return size < DAY ? `${weekday.format(t)}, ${hour}` : weekday.format(t)
}

// What a stretch of time is called: a day or an hour by its own name, others by their ends.
export function spanName({ from, to }: { from: number; to: number }) {
  const long = to - from

  if (long === HOUR) return title(from, HOUR)
  if (Math.abs(long - DAY) <= HOUR) return title((from + to) / 2, DAY)
  if (long < DAY) return `${weekday.format(from)}, ${clock.format(from)} – ${clock.format(to)}`

  return `${day.format(from)} – ${day.format(to - 1)}`
}

// A label under some stretches: every fourth hour, every fifth day, and each new month, which
// needs the room of the days beside it.
function tick(t: number, i: number, span: Span) {
  const d = new Date(t)
  const isLong = span.to - span.from > 10 * DAY

  if (span.size < DAY) return d.getHours() % 4 ? '' : `${d.getHours()}:00`

  const isNear = new Date(t + 4 * DAY).getDate() <= 4, // the name of a month takes its room
    isFirst = i === 0 && !(isLong && isNear)
  if (isFirst || d.getDate() === 1) return day.format(t)

  return isLong && (i % 5 || isNear || d.getDate() <= 4) ? '' : String(d.getDate())
}
