import { expect, test } from 'bun:test'
import {
  baseOf,
  envOf,
  fromURL,
  headersOf,
  isKey,
  keyOf,
  known,
  keysIn,
  modelIn,
  ownerOf,
} from '@/presets'
import { state } from '@/stores/state'
import { newCredential, unused } from '@/stores/config'

const at = (baseURL: string, apis: string[], compat = {}) =>
  known({ ...newCredential(), baseURL, apis, compat })?.name

test('an endpoint is known by its host and dialect, until its quirks are set', () => {
  expect(at('https://api.z.ai/api/paas/v4/', ['chat'])).toBe('Z.ai GLM')
  expect(at('https://api.z.ai/api/anthropic/v1', ['messages'])).toBeUndefined()

  expect(at('https://api.groq.com/openai/v1', ['chat'])).toBe('Groq')
  expect(at('https://api.groq.com/openai/v1', ['chat'], { thinking: 'effort' })).toBeUndefined()

  expect(at('https://api.kimi.ai/coding/v1', ['chat'])).toBe('Kimi')
  expect(at('https://api.kimi.com/coding/v1', ['chat'])).toBe('Kimi')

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

  const kimi = (host: string) => ['Kimi', `https://api.${host}/coding/v1`, 'chat']
  expect(start('https://api.kimi.ai')).toEqual(kimi('kimi.ai'))
  expect(start('https://api.kimi.com')).toEqual(kimi('kimi.com'))
  expect(start('https://api.kimi.com/coding/v1/chat/completions')).toEqual(kimi('kimi.com'))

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
  expect(start('127.0.0.1:11434')).toEqual(['Ollama', 'http://127.0.0.1:11434/v1', 'chat'])
  expect(start('http://host.docker.internal:1234/v1')?.[0]).toBe('LM Studio')
  expect(start('http://127.0.0.1:9000/v1')).toEqual(['Local', 'http://127.0.0.1:9000/v1', 'chat'])
  expect(start('localhost:9000')?.[0]).toBe('Local')
  expect(start('api.example.com/v1')?.[1]).toBe('https://api.example.com/v1')
  expect(start('spark')).toBeUndefined()
  expect(start('0a1b2c.secret')).toBeUndefined()
})

test('in a container, a server on this machine is reached by the name it has there', () => {
  state.inDocker = true
  expect(fromURL('localhost:11434')?.baseURL).toBe('http://host.docker.internal:11434/v1')
  expect(fromURL('http://127.0.0.1:9000/v1')?.baseURL).toBe('http://host.docker.internal:9000/v1')
  expect(fromURL('http://spark:8000')?.baseURL).toBe('http://spark:8000/v1')
  state.inDocker = false
})

test('an address is known in the line it was copied with', () => {
  for (const said of ['"https://api.deepseek.com"', 'base_url="https://api.deepseek.com",'])
    expect(fromURL(said)?.preset).toBe('DeepSeek')
})

test('an example starts its credential, with the key that is in it', () => {
  const key = 'sk-0123456789abcdefghij'
  const start = (text: string) => {
    const c = fromURL(text)
    return c && [c.name, c.apis[0], c.key]
  }

  const curl = `curl https://api.deepseek.com/chat/completions \\
    -H "Authorization: Bearer ${key}" -d '{"model": "deepseek-chat", "max_tokens": 4096}'`
  expect(start(curl)).toEqual(['DeepSeek', 'chat', key])
  expect(start(curl.replace(key, 'YOUR_API_KEY_GOES_HERE'))).toEqual(['DeepSeek', 'chat', ''])
  expect(start(curl.replace(key, '$DEEPSEEK_API_KEY'))).toEqual(['DeepSeek', 'chat', ''])

  const messages = `curl -X POST 'https://a.example/v1/messages' --header 'x-api-key: ${key}'`
  expect(start(messages)).toEqual(['a.example', 'messages', key])

  const python = `client = OpenAI(\n  api_key="${key}",\n  base_url="https://api.x.ai/v1",\n)`
  expect(start(python)?.slice(1)).toEqual([fromURL('https://api.x.ai/v1')!.apis[0], key])

  const env = `OPENAI_API_KEY=${key}\nOPENAI_BASE_URL=https://a.example/v1`
  expect(start(env)).toEqual(['a.example', 'chat', key])
  expect(start(`APP_URL=https://a.example\nDEEPSEEK_API_KEY=${key}`)).toEqual([
    'DeepSeek',
    'chat',
    key,
  ])
  expect(start(`https://a.example/v1\n${key}`)).toEqual(['a.example', 'chat', key])

  expect([curl, python].map(modelIn)).toEqual(['deepseek-chat', ''])
  expect(modelIn('model="a/b:free", max_tokens=4')).toBe('a/b:free')

  const claude = `ANTHROPIC_BASE_URL=https://api.minimax.io/anthropic\nANTHROPIC_AUTH_TOKEN=${key}`
  expect(start(claude)).toEqual(['MiniMax', 'messages', key])
  expect(
    start(`curl https://api.groq.com/openai/v1/models -H "Authorization: Bearer ${key}"`)
  ).toEqual(['Groq', 'chat', key])

  const deployed = 'https://me.openai.azure.com/openai/deployments/gpt',
    azure = `curl "${deployed}/chat/completions?api-version=2024-10-21" -H "api-key: ${key}"`
  expect(fromURL(azure)).toMatchObject({
    baseURL: `${deployed}?api-version=2024-10-21`,
    headers: 'api-key: {key}\nAuthorization:',
  })

  const plan = 'curl https://api.anthropic.com/v1/messages -H "Authorization: Bearer sk-ant-oat01-'
  expect(start(`${plan}${key}"`)).toEqual(['Anthropic', 'messages', ''])

  expect(start('Read https://a.example/docs/v1 first')).toBeUndefined()
  expect(start('two words')).toBeUndefined()
})

test('a base URL is made whole, and rid of what gyrouter adds', () => {
  const cases = {
    '': '',
    ' https://api.x.ai/v1/ ': 'https://api.x.ai/v1',
    'https://api.x.ai/v1/chat/completions': 'https://api.x.ai/v1',
    'https://api.anthropic.com/v1/messages': 'https://api.anthropic.com/v1',
    'https://a.example/v1/models/?version=2': 'https://a.example/v1?version=2',
    'https://a.example/v1/chat': 'https://a.example/v1/chat',
    'api.x.ai/v1': 'https://api.x.ai/v1',
    'spark:8000/v1': 'http://spark:8000/v1',
    '"https://api.x.ai/v1",': 'https://api.x.ai/v1',
    "export OPENAI_BASE_URL='https://api.x.ai/v1'": 'https://api.x.ai/v1',
    'htp://api.x.ai/v1': 'htp://api.x.ai/v1',
  }

  for (const [typed, base] of Object.entries(cases)) expect(baseOf(typed)).toBe(base)
})

test('a key loses what was copied with it', () => {
  const plain = ['abc-1', ' abc-1\n', '"abc-1"', '“abc-1”', '"Bearer abc-1"'],
    named = ['OPENAI_API_KEY=abc-1', 'export HF_TOKEN="abc-1"'],
    headers = ['Authorization: Bearer abc-1', '"x-api-key: abc-1"']

  for (const said of [...plain, ...named, ...headers]) expect(keyOf(said)).toBe('abc-1')
  expect(keyOf('abcKEY==')).toBe('abcKEY==')
})

test('the keys of an .env are known by their looks or their names', () => {
  const plain = '0123456789abcdefghijkl'
  const env = `# mine
export GROQ_API_KEY="gsk_${plain}"
DEEPSEEK_API_KEY=sk-${plain}
MOONSHOT_API_KEY=sk-${plain}k
OPENAI_API_KEY=sk-or-${plain}
CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat-${plain}
GITHUB_TOKEN=ghp_${plain}
DATABASE_URL=postgres://x
XAI_API_KEY=your-key`

  expect(keysIn(env).map(k => k.preset?.name)).toEqual(['Groq', 'DeepSeek', 'Kimi', 'OpenRouter'])

  const elsewhere = `GROQ_API_KEY=gsk_${plain}
OPENAI_API_KEY=sk-${plain}
OPENAI_BASE_URL=https://api.deepseek.com
LITELLM_KEY=${plain}
LITELLM_URL="https://llm.example/v1"
AI_API_KEY=sk-${plain}9`
  expect(keysIn(elsewhere).map(k => [k.preset?.name, k.baseURL])).toEqual([
    ['Groq', undefined],
    ['DeepSeek', 'https://api.deepseek.com/v1'],
    ['Custom HTTP', 'https://llm.example/v1'],
    [undefined, undefined],
  ])

  const several = `GROQ_API_KEY_1=gsk_${plain}1 # the first
GROQ_API_KEY_2='gsk_${plain}2'
gsk_${plain}2
xai-${plain}
sk-${plain}`
  expect(keysIn(several).map(k => [k.preset?.name, k.key])).toEqual([
    ['Groq', `gsk_${plain}1`],
    ['Groq', `gsk_${plain}2`],
    ['xAI', `xai-${plain}`],
    [undefined, `sk-${plain}`],
  ])
})

test('an environment loses what only a shell reads', () => {
  expect(envOf('export A = "b c"\nB=\'d\'\nC=say "e"')).toBe('A=b c\nB=d\nC=say "e"')
  expect(envOf('export A="b"; export B=c;d')).toBe('A=b\nB=c;d')
  expect(envOf('# mine\nset A=b\n$env:B = "c"\nset=d')).toBe('# mine\nA=b\nB=c\nset=d')
})

test('headers are taken from a curl command and from JSON', () => {
  const copied = '-H "X-A: b" \\\n  --header \'X-B: c\'\n"X-C": "d",\nX-D: "e",'
  expect(headersOf(copied)).toBe('X-A: b\nX-B: c\nX-C: d\nX-D: "e",')
})
