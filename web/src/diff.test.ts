import { expect, test } from 'bun:test'
import { diff } from '@/diff'

test('a change is told field by field', () => {
  const was = {
    id: 'glm',
    hidden: false,
    targets: [{ model: 'a', compat: {} }],
    meta: { input: ['text'], price: { input: 1 } },
  }

  const now = {
    id: 'glm',
    hidden: true,
    targets: [{ model: 'b', compat: {} }, { model: 'c' }],
    meta: { input: ['text', 'image'], price: { input: 2 } },
  }

  expect(diff(was, now)).toEqual([
    { path: 'hidden', was: false, now: true },
    { path: 'targets 1 model', was: 'a', now: 'b' },
    { path: 'targets 2', was: undefined, now: { model: 'c' } },
    { path: 'meta input', was: ['text'], now: ['text', 'image'] },
    { path: 'meta price input', was: 1, now: 2 },
  ])
})

test('a field emptied and one never set are the same', () => {
  expect(diff({ a: 1, extra: {} }, { a: 1, note: '', efforts: {}, parked: false })).toEqual([])
})

test('but in extra JSON a zero is a zero', () => {
  const [change] = diff(
    { extra: { chat: { top_p: 1 } } },
    { extra: { chat: { top_p: 1, seed: 0 } } }
  )
  expect(change).toEqual({ path: 'extra chat seed', was: undefined, now: 0 })
})

test('nor is an effort level sent as nothing the same as none', () => {
  const [change] = diff({ efforts: { low: '', high: 'high' } }, { efforts: { high: 'high' } })
  expect(change).toEqual({ path: 'efforts low', was: '', now: undefined })
})

test('things moved are one change', () => {
  const [a, b, c] = [{ model: 'a' }, { model: 'b' }, { model: 'c' }]
  expect(diff({ targets: [a, b, c] }, { targets: [c, a, b] })).toEqual([
    { path: 'targets order', was: [1, 2, 3], now: [3, 1, 2] },
  ])
})
