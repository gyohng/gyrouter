import { expect, test } from 'bun:test'
import { added, total, type Cut } from '@/stores/analytics'
import type { Request } from '@/stores/log'

const cut: Cut = { span: { from: 1000, to: 1300, size: 100 }, by: ['key', 'error'] }

function request(over: Partial<Request>) {
  const tokens = { input: 5, output: 100, cacheRead: 0, cacheWrite: 0, reasoning: 0 }
  const timing = { ttft: 50, duration: 2000, speed: 50 }
  const names = { key: 'k', model: 'm', served: 'm', credential: 'c', error: '' }

  return {
    id: 1,
    ts: 1010,
    attempts: 1,
    cost: 0.5,
    trace: [],
    ...tokens,
    ...timing,
    ...names,
    ...over,
  } as Request
}

test('requests are counted into the stretch and the group they belong to', () => {
  const sums = added([], [request({}), request({ ts: 1099, speed: 200 })], cut, {})

  expect(sums).toHaveLength(1)
  expect(sums[0]).toMatchObject({ t: 1000, group: ['k', ''], requests: 2, output: 200, cost: 1 })
  expect(sums[0]!.speed).toBe(80) // 200 tokens in 2 s and half a second

  const failed = { ts: 1250, error: 'auth', output: 0, speed: 0, ttft: 0 }
  const more = added(sums, [request(failed), request({ ts: 1110, attempts: 2 })], cut, {})

  expect(more.map(s => [s.t, s.errors, s.fellBack])).toEqual([
    [1000, 0, 0],
    [1200, 1, 0],
    [1100, 0, 1],
  ])
  expect(total(more).requests).toBe(4)
})

test('what was not asked for is left out', () => {
  const others = [request({ ts: 999 }), request({ ts: 1300 }), request({ served: 'x', model: 'y' })]
  const sums = added([], others, cut, { model: 'm' })

  expect(sums).toBeEmpty()
  expect(added(sums, [request({ model: 'combo' })], cut, { model: 'm' })).toHaveLength(1)

  const some = [request({ client: 'Codex 2' }), request({ client: 'curl' })]
  expect(added([], some, cut, { text: '2 codex' })[0]?.requests).toBe(1)
  expect(added([], [request({ model: 'gpt-5.4' })], cut, { text: 'gpt5.4' })).toEqual([])
})
