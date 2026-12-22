import { expect, test } from 'bun:test'
import { against } from '@/format'

test('a change is told in percent, and a large one in times', () => {
  expect([120, 88, 100, 420, 2500, 0].map(n => against(n, 100))).toEqual([
    '+20%',
    '−12%',
    '+0%',
    '×4.2',
    '×25',
    '−100%',
  ])
})
