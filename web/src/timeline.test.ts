import { afterAll, beforeAll, expect, test } from 'bun:test'
import { now } from '@/stores/state'
import { middle, spanOf, stretches } from '@/timeline'

const zone = process.env.TZ ?? ''
beforeAll(() => void (process.env.TZ = 'Europe/London'))
afterAll(() => void (process.env.TZ = zone))

const days = (from: string, to: string) => spanOf('custom', { from, to })

test('a day is whole where the clocks change', () => {
  expect(stretches(days('2026-03-29', '2026-03-29'))).toHaveLength(23)
  expect(stretches(days('2026-10-25', '2026-10-25'))).toHaveLength(25)
})

test('a week lasts to midnight on the night the clocks go back', () => {
  const was = now.value
  now.value = new Date('2026-10-25T23:30').getTime()

  expect(spanOf('7d').to).toBe(new Date('2026-10-26T00:00').getTime())
  now.value = was
})

test('a month begins on its first', () => {
  const was = now.value
  now.value = new Date('2026-10-31T23:30').getTime()

  expect(stretches(spanOf('month'))).toHaveLength(31 + 1) // the hour the clocks went back
  expect(spanOf('month').from).toBe(new Date('2026-10-01T00:00').getTime())
  now.value = was
})

test('a bar belongs to its day after the clocks change', () => {
  const dates = (span: ReturnType<typeof days>) =>
    stretches(span).map(s => new Date(middle(s.t, span)).getDate())

  expect(dates(days('2026-03-27', '2026-03-31'))).toEqual([27, 28, 29, 30, 31])
  expect(dates(days('2026-10-24', '2026-10-27'))).toEqual([24, 25, 26, 27, 27]) // an hour is left
})

test('an hour begins with the clock on the wall', () => {
  const was = now.value
  process.env.TZ = 'Asia/Kolkata' // half an hour off
  now.value = new Date('2026-12-24T13:40').getTime()

  expect(new Date(spanOf('24h').to).getHours()).toBe(14)
  expect(new Date(spanOf('24h').to).getMinutes()).toBe(0)
  now.value = was
  process.env.TZ = 'Europe/London'
})
