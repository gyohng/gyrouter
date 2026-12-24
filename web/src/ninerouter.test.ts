import { expect, test } from 'bun:test'
import { fromNineRouter, type Backup } from '@/ninerouter'
import type { ConfigFile } from '@/stores/config'

const backup: Backup = {
  providerConnections: [
    { provider: 'glm', authType: 'apikey', apiKey: 'sk-second', priority: 2, isActive: true },
    { provider: 'glm', authType: 'apikey', apiKey: 'sk-first', priority: 1, isActive: true },
    { provider: 'glm', authType: 'apikey', apiKey: 'sk-off', priority: 3, isActive: false },
    { provider: 'openai', authType: 'oauth', isActive: true },
    { provider: 'node-1', authType: 'apikey', apiKey: 'sk-node', isActive: true },
  ],
  providerNodes: [
    {
      id: 'node-1',
      type: 'anthropic-compatible',
      prefix: 'spark',
      name: 'Spark',
      baseUrl: 'http://spark.example/v1',
    },
  ],
  customModels: [
    { providerAlias: 'glm', id: 'glm-5', type: 'llm', name: 'GLM 5', caps: { vision: true } },
  ],
  combos: [
    { name: 'both', models: ['glm/glm-5', 'spark/big', 'gone/model'] },
    { name: 'none', models: ['gone/model'] },
  ],
  apiKeys: [
    { name: 'open', key: 'gy-open', note: null, isActive: true },
    {
      name: 'narrow',
      key: 'gy-narrow',
      note: 'for a test',
      isActive: true,
      access: { restricted: true, allow: ['gone/model'] },
    },
  ],
}

const empty = (): ConfigFile => ({ credentials: [], models: [], keys: [] })

test('a backup becomes credentials, models and keys', () => {
  const file = empty()
  const left = fromNineRouter(backup, file)

  expect(left).toEqual(['openai', 'glm (switched off)', 'the combo none'])

  const names = file.credentials.map(c => `${c.name} ${c.key}`)
  expect(names).toEqual(['Spark sk-node', 'Z.ai GLM sk-first', 'Z.ai GLM 2 sk-second'])

  const [spark, first, second] = file.credentials
  expect(spark!.apis).toEqual(['messages'])
  expect(spark!.baseURL).toBe('http://spark.example/v1')

  const glm = file.models.find(m => m.id === 'glm/glm-5')!
  expect(glm.targets.map(t => t.credential)).toEqual([first!.id, second!.id])
  expect(glm.meta.input).toEqual(['text', 'image'])

  const both = file.models.find(m => m.id === 'both')!
  expect(both.targets.map(t => t.use)).toEqual(['glm/glm-5', 'spark/big'])
  expect(file.models.find(m => m.id === 'none')).toBeUndefined()

  const models = Object.fromEntries(file.keys.map(k => [k.name, k.models]))
  expect(models).toEqual({ open: [], narrow: ['!*'] })
})

test('a model named by its path has an id with one slash between names', () => {
  const file = empty()
  const customModels = [{ providerAlias: 'glm', id: '/models/qwen', type: 'llm', name: 'Qwen' }]
  const combos = [{ name: 'local', models: ['glm//models/qwen'] }]
  fromNineRouter({ ...backup, customModels, combos }, file)

  const [qwen, local] = file.models
  expect([qwen!.id, qwen!.targets[0]!.model]).toEqual(['glm/models/qwen', '/models/qwen'])
  expect(local!.targets[0]!.use).toBe('glm/models/qwen')
})

test('a backup added twice adds nothing more', () => {
  const file = empty()
  fromNineRouter(backup, file)

  const once = JSON.stringify(file)
  fromNineRouter(backup, file)

  expect(JSON.stringify(file)).toBe(once)
})

test('another account from a second backup serves the models that are here', () => {
  const file = empty()
  fromNineRouter(backup, file)

  const glm = file.models.find(m => m.id === 'glm/glm-5')!
  for (const t of glm.targets) t.efforts = { high: 'max' }
  glm.targets.push({ ...glm.targets[0]!, credential: '', model: '', use: 'spark/big' })

  const [connection] = backup.providerConnections
  const providerConnections = [{ ...connection!, apiKey: 'sk-third' }]
  fromNineRouter({ ...backup, providerConnections }, file)

  const third = file.credentials.at(-1)!
  expect(third.name).toBe('Z.ai GLM 3')
  expect(glm.targets.map(t => t.credential).indexOf(third.id)).toBe(2)
  expect(glm.targets[2]!.efforts).toEqual({ high: 'max' })
  expect(glm.targets).toHaveLength(4)
})

test('models named by a short name of 9router come along', () => {
  const file = empty()
  const deepseek = { provider: 'deepseek', authType: 'apikey', isActive: true, apiKey: 'k' },
    grok = { provider: 'grok-cli', authType: 'oauth', isActive: true }
  const customModels = [{ providerAlias: 'gcli', id: 'grok-4', type: 'llm', name: 'Grok 4' }],
    combos = [{ name: 'deep', models: ['ds/deepseek-chat'] }]

  fromNineRouter({ ...backup, providerConnections: [deepseek, grok], customModels, combos }, file)

  expect(file.models.map(m => m.id)).toContain('gcli/grok-4')
  expect(file.models.map(m => m.id)).toContain('ds/deepseek-chat')
})

test('two accounts that sign in are two, though they look alike', () => {
  const file = empty()
  const grok = { provider: 'grok-cli', authType: 'oauth', isActive: true }
  const customModels = [{ providerAlias: 'grok-cli', id: 'grok-4', type: 'llm', name: 'Grok 4' }]
  const two = { ...backup, providerConnections: [grok, grok], customModels }
  fromNineRouter(two, file)

  expect(file.credentials.map(c => c.name)).toEqual(['Grok', 'Grok 2'])
  const asked = file.models.find(m => m.id === 'grok-cli/grok-4')!.targets.map(t => t.credential)
  expect(asked).toEqual(file.credentials.map(c => c.id))

  const once = JSON.stringify(file)
  fromNineRouter(two, file)
  expect(JSON.stringify(file)).toBe(once)
})
