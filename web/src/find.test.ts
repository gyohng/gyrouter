import { expect, test } from 'bun:test'
import { fits } from '@/find'

test('every word typed has to be there, in any order', () => {
  const found = (typed: string) => fits('Claude/claude-opus-5-6', typed)

  expect(['', ' ', 'opus 5', '5 OPUS', 'opus ', 'claude-op'].filter(found)).toHaveLength(6)
  expect(['opus 7', 'sonnet'].filter(found)).toHaveLength(0)
})

test('a version is found whichever way it is written', () => {
  const finds = (typed: string, name: string) =>
    expect([typed, fits(name, typed)]).toEqual([typed, true])
  const misses = (typed: string, name: string) =>
    expect([typed, fits(name, typed)]).toEqual([typed, false])

  finds('opus5', 'claude-opus-5-6')
  finds('opus 5.6', 'claude-opus-5-6')
  finds('GPT5.4 mini', 'oai/gpt-5.4-mini')
  finds('glm_5.3', 'zai-org/GLM-5.3')
  finds('qwen-3-235b', 'qwen/qwen3-235b')
  finds('jose', 'José')
  finds('héllo5', 'hello-5')

  misses('5.6', 'gpt-56')
  misses('gpt54', 'gpt-5.4')
  misses('gpt-5.4', 'gpt-54')
  misses('c++ (a', 'c-a')
})
