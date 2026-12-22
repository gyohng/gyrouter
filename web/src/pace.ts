import type { Quota } from '@/stores/quota'
import { DAY, HOUR } from '@/timeline'

const UNITS = { hour: HOUR, day: DAY, week: 7 * DAY }

// When the period of a limit began: its name says how long it is, "5 hours" or "Month, code".
// What is counted per hour or day is let go bit by bit, and has no beginning.
function beganAt({ name, resetAt }: Quota) {
  const [, n, unit] = /(\d+|five)?\s*(hour|day|week|month)/i.exec(name) ?? []
  if (!resetAt || !unit || name.includes(' per ')) return

  const many = n === 'five' ? 5 : Number(n ?? 1),
    word = unit.toLowerCase()
  if (word === 'month') return new Date(resetAt).setMonth(new Date(resetAt).getMonth() - many)

  return resetAt - many * UNITS[word as keyof typeof UNITS]
}

// paceOf is how much of a limit's period has passed, and when the limit is spent if it goes on
// as it did until it was read: only where that is before it resets, and enough was used to tell.
export function paceOf(q: Quota, read: number, now: number) {
  const from = beganAt(q),
    used = q.amount / q.limit
  if (!from || read <= from || now >= q.resetAt! || used >= 1) return

  const length = q.resetAt! - from,
    spentAt = read + ((read - from) * (1 - used)) / used

  const isTelling = read - from >= length * 0.05 && used >= 0.2
  const isSoon = spentAt > now && spentAt < q.resetAt!
  return { passed: (now - from) / length, spentAt: isTelling && isSoon ? spentAt : undefined }
}
