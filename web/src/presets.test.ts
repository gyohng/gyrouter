import { expect, test } from 'bun:test'
import { known } from '@/presets'
import { newCredential } from '@/stores/config'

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
