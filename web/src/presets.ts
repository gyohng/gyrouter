import { newCredential, type Compat, type Credential, type Extra } from '@/stores/config'

// A preset fills the credential form and nothing else: the server knows nothing of it, and
// everything it fills stays editable.
export type Preset = {
  name: string
  says: string // the line under its name in the grid
  apis: string[] // preferred first
  baseURL: string
  compat?: Compat
  extra?: Extra
}

const chat = ['chat'],
  local = ['chat', 'completions']

const effort = { thinking: 'effort' },
  toggle = { thinking: 'toggle', replayReasoning: true },
  template = { thinking: 'template' }

export const groups: { title: string; presets: Preset[] }[] = [
  {
    title: 'APIs',
    presets: [
      {
        name: 'OpenAI',
        says: 'responses, chat',
        apis: ['responses', 'chat'],
        baseURL: 'https://api.openai.com/v1',
        compat: { ...effort, maxTokens: 'max_completion_tokens', promptCacheKey: true },
      },
      {
        name: 'Anthropic',
        says: 'messages',
        apis: ['messages'],
        baseURL: 'https://api.anthropic.com/v1',
        compat: { thinking: 'adaptive' },
      },
      {
        name: 'OpenRouter',
        says: 'chat',
        apis: chat,
        baseURL: 'https://openrouter.ai/api/v1',
        compat: { thinking: 'reasoning', cacheControl: true },
      },
      {
        name: 'Z.ai GLM',
        says: 'chat · coding plan',
        apis: chat,
        baseURL: 'https://api.z.ai/api/coding/paas/v4',
        compat: { ...toggle, maxTokens: 'max_tokens' },
        extra: { chat: { thinking: { clear_thinking: false } } },
      },
      {
        name: 'Kimi',
        says: 'chat · coding plan',
        apis: chat,
        baseURL: 'https://api.kimi.com/coding/v1',
        compat: toggle,
      },
      {
        name: 'DeepSeek',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.deepseek.com/v1',
        compat: toggle,
      },
      {
        name: 'MiniMax',
        says: 'messages',
        apis: ['messages'],
        baseURL: 'https://api.minimax.io/anthropic/v1',
      },
      { name: 'xAI', says: 'chat', apis: chat, baseURL: 'https://api.x.ai/v1', compat: effort },
      {
        name: 'Groq',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.groq.com/openai/v1',
        compat: effort,
      },
      {
        name: 'Cerebras',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.cerebras.ai/v1',
        compat: effort,
      },
      {
        name: 'Mistral',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.mistral.ai/v1',
        compat: effort,
      },
      {
        name: 'Together',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.together.xyz/v1',
        compat: effort,
      },
      {
        name: 'Fireworks',
        says: 'chat',
        apis: chat,
        baseURL: 'https://api.fireworks.ai/inference/v1',
        compat: effort,
      },
      {
        name: 'NVIDIA',
        says: 'chat',
        apis: chat,
        baseURL: 'https://integrate.api.nvidia.com/v1',
        compat: effort,
      },
      {
        name: 'Gemini',
        says: 'chat, OpenAI-style',
        apis: chat,
        baseURL: 'https://generativelanguage.googleapis.com/v1beta/openai',
        compat: effort,
      },
    ],
  },
  {
    title: 'Local servers',
    presets: [
      {
        name: 'LM Studio',
        says: 'four dialects',
        apis: ['chat', 'responses', 'messages', 'completions'],
        baseURL: 'http://localhost:1234/v1',
      },
      {
        name: 'Ollama',
        says: 'chat, completions',
        apis: local,
        baseURL: 'http://localhost:11434/v1',
      },
      {
        name: 'vLLM',
        says: 'chat, completions',
        apis: local,
        baseURL: 'http://localhost:8000/v1',
        compat: template,
      },
      {
        name: 'llama.cpp',
        says: 'chat, completions',
        apis: local,
        baseURL: 'http://localhost:8080/v1',
        compat: template,
      },
    ],
  },
  {
    title: 'Anything else',
    presets: [{ name: 'Custom HTTP', says: 'any base URL', apis: chat, baseURL: '' }],
  },
]

// fresh is the credential a preset starts.
export function fresh(p: Preset): Credential {
  return {
    ...newCredential(),
    name: p.name,
    preset: p.name,
    apis: [...p.apis],
    baseURL: p.baseURL,
    extra: structuredClone(p.extra ?? {}),
    compat: { ...p.compat },
  }
}
