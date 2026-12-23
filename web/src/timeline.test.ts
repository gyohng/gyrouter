import { afterAll, beforeAll, expect, test } from 'bun:test'
import { middle, spanOf, stretches } from '@/timeline'

const zone = process.env.TZ ?? ''
beforeAll(() => void (process.env.TZ = 'Europe/London'))
afterAll(() => void (process.env.TZ = zone))

const days = (from: string, to: string) => spanOf('custom', { from, to })

test('a day is whole where the clocks change', () => {
  expect(stretches(days('2026-03-29', '2026-03-29'))).toHaveLength(23)
  expect(stretches(days('2026-10-25', '2026-10-25'))).toHaveLength(25)
})

test('a bar belongs to its day after the clocks change', () => {
  const dates = (span: ReturnType<typeof days>) =>
    stretches(span).map(s => new Date(middle(s.t, span)).getDate())

  expect(dates(days('2026-03-27', '2026-03-31'))).toEqual([27, 28, 29, 30, 31])
  expect(dates(days('2026-10-24', '2026-10-27'))).toEqual([24, 25, 26, 27, 27]) // an hour is left
})
