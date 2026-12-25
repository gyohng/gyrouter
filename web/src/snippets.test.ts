import { expect, test } from 'bun:test'
import { clients } from '@/snippets'

const meta = { kind: 'chat', name: '', output: [], tools: true, context: 200000, maxOutput: 0 }
const pi = clients.find(c => c.name === 'pi')!

function listed(levels: string[], price = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }) {
  const about = { ...meta, id: 'glm/glm-5.4', input: ['text'], reasoning: true, levels, price }
  const said = pi.snippet('http://gyrouter', 'KEY', [about]).replace(/^\/\/.*\n/, '')

  return JSON.parse(said).providers.gyrouter.models[0]
}

test('pi is told which efforts a model has, and what switches thinking off', () => {
  const usual = ['low', 'medium', 'high']

  expect(listed([]).thinkingLevelMap).toBeUndefined()
  expect(listed(usual).thinkingLevelMap).toEqual({ off: null, minimal: null })
  expect(listed(['none', 'minimal', ...usual, 'max']).thinkingLevelMap).toEqual({
    off: 'none',
    max: 'max',
  })
})

test('pi is told all four prices or none', () => {
  expect(listed([]).cost).toBeUndefined()

  const cost = listed([], { input: 1, output: 3, cacheRead: 0.1, cacheWrite: 0 }).cost
  expect(cost).toEqual({ input: 1, output: 3, cacheRead: 0.1, cacheWrite: 1 })
})
