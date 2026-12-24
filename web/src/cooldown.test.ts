import { expect, test } from 'bun:test'
import { lasting, millis, waits } from '@/cooldown'

test('durations are read as Go writes them', () => {
  expect(['250ms', '2s', '1m30s', '1.5h', '0'].map(millis)).toEqual([
    250, 2000, 90_000, 5_400_000, 0,
  ])
  expect(['', '5', 'soon', '3 days'].map(millis)).toEqual([NaN, NaN, NaN, NaN])
})

test('durations are taken as people write them', () => {
  const said = [
    '30 S',
    '1 min',
    '1m 30s',
    '1,5s',
    '90sec',
    '2 hours',
    '1 minute 5 seconds',
    '250ms',
  ]
  expect(said.map(lasting)).toEqual(['30s', '1m', '1m30s', '1.5s', '90s', '2h', '1m5s', '250ms'])
})

test('a wait doubles until it is the probe interval', () => {
  expect(waits(2000, 15_000)).toEqual([2000, 4000, 8000, 15_000])
  expect(waits(60_000, 5000)).toEqual([5000])
  expect(waits(0, 5000)).toEqual([0])
})
