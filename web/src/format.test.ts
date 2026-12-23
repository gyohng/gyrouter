import { expect, test } from 'bun:test'
import { against, money } from '@/format'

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

test('money has its thousands set apart, and four places below a cent', () => {
  expect([7409.914, 5.619, 0.0045, 0.00001, 0].map(money)).toEqual([
    '$7,409.91',
    '$5.62',
    '$0.0045',
    '<$0.0001',
    '–',
  ])
})
