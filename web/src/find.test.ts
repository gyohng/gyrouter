import { expect, test } from 'bun:test'
import { fits } from '@/find'

test('every word typed has to be there, in any order', () => {
  const found = (typed: string) => fits('Claude/claude-opus-5-6', typed)

  expect(['', ' ', 'opus 5', '5 OPUS', 'opus ', 'claude-op'].filter(found)).toHaveLength(6)
  expect(['opus 7', 'opus5', 'sonnet'].filter(found)).toHaveLength(0)
})
