import { expect, test } from 'bun:test'
import { isPast, paceOf } from '@/pace'
import { DAY, HOUR } from '@/timeline'

const now = Date.UTC(2026, 5, 15)

function pace(name: string, amount: number, left: number, age = 0) {
  const q = { name, amount, limit: 100, unit: '%', resetAt: now + left }
  const got = paceOf(q, now - age, now)
  if (!got) return

  const { passed, spentAt } = got
  return [Math.round(passed * 100), spentAt && Math.round((spentAt - now) / HOUR)]
}

test('how far a period has run, and in how many hours its limit is spent', () => {
  expect(pace('5 hours', 50, HOUR)).toEqual([80, undefined])
  expect(pace('Claude and GPT, five hour', 90, 2.5 * HOUR)).toEqual([50, 0])
  expect(pace('Gemini, weekly', 80, 3.5 * DAY)).toEqual([50, 21])
  expect(pace('Tools, 1 month', 2, 15 * DAY)).toEqual([52, undefined])
})

test('a month is as long as it is', () => {
  const half = (from: number, to: number) => {
    const q = { name: 'Month', amount: 10, limit: 100, unit: '%', resetAt: to }
    return paceOf(q, (from + to) / 2, (from + to) / 2)?.passed
  }

  expect(half(Date.UTC(2026, 2, 1), Date.UTC(2026, 3, 1))).toBe(0.5)
  expect(half(Date.UTC(2026, 1, 28), Date.UTC(2026, 2, 31))).toBe(0.5)
})

test('too early, or too little, to tell', () => {
  expect(pace('1 week', 30, 6.9 * DAY)).toEqual([1, undefined])
  expect(pace('1 week', 15, 6 * DAY)).toEqual([14, undefined])
})

test('a figure from before is of the time until then', () => {
  expect(pace('1 week', 50, 3.5 * DAY, DAY)).toEqual([50, 36])
  expect(pace('1 week', 68, 76 * HOUR, 23 * HOUR)).toEqual([55, undefined]) // in 9 h, from 23 h ago
  expect(pace('1 week', 90, 3.5 * DAY, DAY)).toEqual([50, undefined])
})

test('nothing of what is spent, has no period, or is past it', () => {
  expect(pace('1 week', 100, DAY)).toBeUndefined()
  expect(pace('Balance', 5, DAY)).toBeUndefined()
  expect(pace('Tokens per day', 5, HOUR)).toBeUndefined()
  expect(pace('5 hours', 5, -HOUR)).toBeUndefined()
})

test('what was read before a limit started over says nothing of it now', () => {
  const past = (name: string, age: number, resetAt = 0) =>
    isPast({ name, amount: 9, limit: 10, unit: 'requests', resetAt }, now - age, now)

  expect(past('Requests', HOUR, now - 1)).toBe(true)
  expect(past('Requests', HOUR, now + 1)).toBe(false)
  expect(past('Requests per minute', HOUR)).toBe(true)
  expect(past('Requests per day', HOUR)).toBe(false)
  expect(past('Balance', 40 * DAY)).toBe(false)
})
