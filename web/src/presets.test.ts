import { expect, test } from 'bun:test'
import { fromURL, isKey, known, ownerOf } from '@/presets'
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

test('a pasted address starts its preset, or a custom one', () => {
  const start = (address: string) => {
    const c = fromURL(address)
    return c && [c.name, c.baseURL, c.apis[0]]
  }

  expect(start('https://api.groq.com')).toEqual(['Groq', 'https://api.groq.com/openai/v1', 'chat'])
  expect(start('https://api.deepseek.com/v1/chat/completions')?.[0]).toBe('DeepSeek')
  expect(start('https://api.openai.com/v1/models')?.[0]).toBe('OpenAI')
  expect(start('http://localhost:11434/')?.[0]).toBe('Ollama')

  expect(start('http://spark:8000')).toEqual(['spark', 'http://spark:8000/v1', 'chat'])
  expect(start('https://api.z.ai/api/anthropic/v1/messages')).toEqual([
    'api.z.ai',
    'https://api.z.ai/api/anthropic/v1',
    'messages',
  ])
  expect(start('http://spark:8000/chat/completions?v=1')?.[1]).toBe('http://spark:8000')
  expect(start('http://spark:8000/models')?.[1]).toBe('http://spark:8000')
  expect(start('http://spark:8000/v1/responses')?.[2]).toBe('responses')
  expect(start('localhost:11434')?.[0]).toBe('Ollama')
  expect(start('api.example.com/v1')?.[1]).toBe('https://api.example.com/v1')
  expect(start('spark')).toBeUndefined()
  expect(start('0a1b2c.secret')).toBeUndefined()
})
