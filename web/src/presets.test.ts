import { expect, test } from 'bun:test'
import { isKey, known, ownerOf } from '@/presets'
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

test('a pasted key tells whose it is, where it can', () => {
  const rest = 'x'.repeat(30),
    owner = (start: string) => ownerOf(start + rest)?.name

  expect(owner('sk-proj-')).toBe('OpenAI')
  expect(owner('sk-ant-api03-')).toBe('Anthropic')
  expect(owner('sk-ant-oat01-')).toBe('Claude Code')
  expect(owner('sk-or-v1-')).toBe('OpenRouter')
  expect(owner('AQ.')).toBe('Gemini')
  expect(owner('sk-')).toBeUndefined()

  expect(isKey(`sk-${rest}`)).toBe(true)
  expect(isKey('OpenRouter')).toBe(false)
})
