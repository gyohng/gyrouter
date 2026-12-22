import { expect, test } from 'bun:test'
import { known } from '@/presets'
import { newCredential, unused } from '@/stores/config'

const at = (baseURL: string, apis: string[], compat = {}) =>
  known({ ...newCredential(), baseURL, apis, compat })?.name

test('an endpoint is known by its host and dialect, until its quirks are set', () => {
  expect(at('https://api.z.ai/api/paas/v4/', ['chat'])).toBe('Z.ai GLM')
  expect(at('https://api.z.ai/api/anthropic/v1', ['messages'])).toBeUndefined()

  expect(at('https://api.groq.com/openai/v1', ['chat'])).toBe('Groq')
  expect(at('https://api.groq.com/openai/v1', ['chat'], { thinking: 'effort' })).toBeUndefined()

  expect(at('https://llm.example.net/v1', ['chat'])).toBeUndefined()
  expect(at('', ['chat'])).toBeUndefined()
})

test('one more of a name is numbered', () => {
  const others = [{ name: 'Codex' }, { name: 'Codex 2' }]

  expect(unused('Claude', others)).toBe('Claude')
  expect(unused('Codex', others)).toBe('Codex 3')
  expect(unused('Codex 2', others)).toBe('Codex 3')
})
