import { expect, test } from 'bun:test'
import { millis, waits } from '@/cooldown'

test('durations are read as Go writes them', () => {
  expect(['250ms', '2s', '1m30s', '1.5h', '0'].map(millis)).toEqual([
    250, 2000, 90_000, 5_400_000, 0,
  ])
  expect(['', '5', '2 s', 'soon'].map(millis)).toEqual([NaN, NaN, NaN, NaN])
})

test('a wait doubles until it is the probe interval', () => {
  expect(waits(2000, 15_000)).toEqual([2000, 4000, 8000, 15_000])
  expect(waits(60_000, 5000)).toEqual([5000])
  expect(waits(0, 5000)).toEqual([0])
})
