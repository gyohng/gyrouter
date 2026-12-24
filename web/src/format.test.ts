import { expect, test } from 'bun:test'
import { against, money, price, secs, share } from '@/format'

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

test('little is not told as nothing', () => {
  expect([share(3, 20_000), share(0, 20_000), share(17, 1284)]).toEqual(['<0.1%', '0.0%', '1.3%'])
  expect([0.075, 0.004, 3].map(price)).toEqual(['0.075', '0.004', '3.00'])
  expect([40, 60, 0].map(ms => secs(ms))).toEqual(['<0.1s', '0.1s', '–'])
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
