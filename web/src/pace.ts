import type { Quota } from '@/stores/quota'
import { DAY, HOUR } from '@/timeline'

const UNITS = { minute: HOUR / 60, hour: HOUR, day: DAY, week: 7 * DAY }

// When the period of a limit began: its name says how long it is, "5 hours" or "Month, code".
// What is counted per hour or day is let go bit by bit, and has no beginning.
function beganAt({ name, resetAt }: Quota) {
  const said = name.toLowerCase()
  const [, n, unit] = /(\d+|five)?\s*(hour|day|week|month)/.exec(said) ?? []
  if (!resetAt || !unit || said.includes(' per ')) return

  const many = n === 'five' ? 5 : Number(n ?? 1)
  return unit === 'month'
    ? monthsBefore(resetAt, many)
    : resetAt - many * UNITS[unit as keyof typeof UNITS]
}

// The same day of an earlier month, or the last of one too short to have it.
function monthsBefore(t: number, many: number) {
  const at = new Date(t),
    day = at.getUTCDate()

  at.setUTCMonth(at.getUTCMonth() - many)
  if (at.getUTCDate() !== day) at.setUTCDate(0)
  return at.getTime()
}

// isPast is whether a limit has started over since it was read. One counted per minute, hour or
// day has when that long has passed, also where no reset is stated.
export function isPast({ name, resetAt }: Quota, read: number, now: number) {
  const unit = / per (minute|hour|day)$/.exec(name)?.[1] as keyof typeof UNITS | undefined,
    end = resetAt || (unit && read + UNITS[unit])

  return !!end && now >= end
}

// paceOf is how much of a limit's period has passed, and when the limit is spent if it goes on
// as it did until it was read: only where that is before it resets, enough was used to tell, and
// the reading is not older than what it foretells is far.
export function paceOf(q: Quota, read: number, now: number) {
  const from = beganAt(q),
    used = q.amount / q.limit
  if (!from || read <= from || now >= q.resetAt! || used >= 1) return

  const length = q.resetAt! - from,
    spentAt = read + ((read - from) * (1 - used)) / used

  const isTelling = read - from >= length * 0.05 && used >= 0.2
  const isSoon = spentAt - now > now - read && spentAt < q.resetAt!
  return { passed: (now - from) / length, spentAt: isTelling && isSoon ? spentAt : undefined }
}
