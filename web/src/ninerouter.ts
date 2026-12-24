// A 9router backup, turned into credentials, models and keys added to this config.
import { fresh, groups, type Preset } from '@/presets'
import {
  clone,
  isPeer,
  newKey,
  newModel,
  newTarget,
  placeOf,
  unused,
  type ConfigFile,
  type Credential,
  type Model,
  type Target,
} from '@/stores/config'

type Connection = {
  provider: string
  authType: string
  name?: string
  apiKey?: string
  priority?: number
  isActive: boolean
  providerSpecificData?: { connectionProxyEnabled?: boolean; connectionProxyUrl?: string }
}

type Node = {
  id: string
  type: string
  apiType?: string
  prefix: string
  name: string
  baseUrl: string
}

type CustomModel = {
  providerAlias: string
  id: string
  type: string
  name: string
  caps?: { vision?: boolean; reasoning?: boolean }
}

export type Backup = {
  providerConnections: Connection[]
  providerNodes: Node[]
  customModels: CustomModel[]
  combos: { name: string; models: string[] }[]
  apiKeys: {
    name: string
    key: string
    note: string | null
    isActive: boolean
    access?: { restricted: boolean; allow: string[] }
  }[]
}

// 9router's built-in providers, by the preset that reaches the same account.
const PRESETS: Record<string, string> = {
  openai: 'OpenAI',
  anthropic: 'Anthropic',
  openrouter: 'OpenRouter',
  glm: 'Z.ai GLM',
  kimi: 'Kimi',
  deepseek: 'DeepSeek',
  minimax: 'MiniMax',
  xai: 'xAI',
  groq: 'Groq',
  cerebras: 'Cerebras',
  mistral: 'Mistral',
  together: 'Together',
  fireworks: 'Fireworks',
  nvidia: 'NVIDIA',
  gemini: 'Gemini',
  'grok-cli': 'Grok',
}

// What its own pages call the models of a few of them by.
const LONG: Record<string, string> = { ds: 'deepseek', gcli: 'grok-cli' }

const KINDS: Record<string, string> = { embedding: 'embedding', stt: 'transcription' }

const presets = groups.flatMap(g => g.presets),
  preset = (name: string) => presets.find(p => p.name === name)

// not randomUUID, which a page over plain http has not got
const newID = () => Math.random().toString(36).slice(2, 8)

// an empty key is left out of the export, and an account's key is no part of it
const reach = (c: Credential) => `${c.auth} ${placeOf(c.baseURL)} ${c.auth === 'key' ? c.key : ''}`

// fromNineRouter adds what the backup holds to the file, and says what it left out: an
// account that signs in comes signed out, and one only a vendor's CLI may use stays behind.
export function fromNineRouter(b: Backup, file: ConfigFile) {
  const nodes = new Map(b.providerNodes.map(n => [n.id, n]))
  const byPrefix = new Map<string, string[]>() // credential ids, first to try first
  const left: string[] = []
  const pushed = new Set<string>() // ids of the credentials that were not here

  const ordered = b.providerConnections.toSorted((x, y) => (x.priority ?? 0) - (y.priority ?? 0))

  for (const c of ordered) {
    const node = nodes.get(c.provider)
    const from = node ? custom(node) : preset(PRESETS[c.provider] ?? '')
    const said = node?.name ?? c.provider

    if (!c.isActive || !from || (c.authType === 'oauth') !== !!from.oauth) {
      left.push(c.isActive ? said : `${said} (switched off)`)
      continue
    }

    const prefix = node?.prefix ?? c.provider,
      ids = byPrefix.get(prefix) ?? []

    const name = unused(node?.name ?? from.name, file.credentials)
    const cr = { ...fresh(from), id: newID(), name, key: c.apiKey ?? '' }

    const proxy = c.providerSpecificData
    if (proxy?.connectionProxyEnabled) cr.proxy = proxy.connectionProxyUrl ?? ''

    // the same backup added twice reaches the same accounts; two that sign in look alike
    const same = file.credentials.find(
      x => reach(x) === reach(cr) && (cr.auth === 'key' || !ids.includes(x.id))
    )
    if (!same) {
      file.credentials.push(cr)
      pushed.add(cr.id)
    }

    byPrefix.set(prefix, [...ids, same?.id ?? cr.id])
  }

  const have = new Set(file.models.map(m => m.id))

  // vLLM names a model by its path, and an id takes one slash between names.
  const idOf = (ref: string) => ref.replace(/\/{2,}/g, '/')

  // An account that was not here serves the models that are, after those of its kind.
  const join = (m: Model, { targets }: Model) => {
    const own = (t: Target) => file.credentials.find(c => c.id === t.credential)

    for (const t of targets.filter(t => pushed.has(t.credential ?? ''))) {
      const alike = m.targets.filter(o => o.model === t.model)
      if (alike.some(o => o.credential === t.credential)) continue

      const last = alike.findLast(o => isPeer(own(t)!, own(o)))
      if (!last) continue

      const beside = { ...clone(last), credential: t.credential!, parked: false }
      m.targets.splice(m.targets.indexOf(last) + 1, 0, beside)
    }
  }

  const add = (id: string, made: () => Model | undefined) => {
    const m = made()
    if (!m) return

    const here = file.models.find(o => o.id === id)
    if (here) return join(here, m)

    file.models.push(m)
    have.add(id)
  }

  const served = (ref: string) => {
    const at = ref.indexOf('/'),
      by = ref.slice(0, at)
    const ids = byPrefix.get(by) ?? byPrefix.get(LONG[by] ?? '')
    if (!ids) return

    const model = ref.slice(at + 1)
    const targets = ids.map(credential => ({ ...newTarget(), credential, model }))

    return { ...newModel(), id: idOf(ref), targets }
  }

  for (const m of b.customModels) {
    const ref = `${nodes.get(m.providerAlias)?.prefix ?? m.providerAlias}/${m.id}`

    add(idOf(ref), () => {
      const model = served(ref)
      if (!model) return

      const input = m.caps?.vision ? ['text', 'image'] : []
      const reasoning = !!m.caps?.reasoning
      model.meta = { ...model.meta, name: m.name, kind: KINDS[m.type] ?? '', input, reasoning }

      return model
    })
  }

  for (const ref of b.combos.flatMap(c => c.models)) add(idOf(ref), () => served(ref))

  // A combo of nothing this config has is left out, as its connections were.
  for (const c of b.combos) {
    const targets = c.models
      .map(idOf)
      .filter(id => have.has(id))
      .map(use => ({ ...newTarget(), use }))
    if (!targets.length && !have.has(c.name)) left.push(`the combo ${c.name}`)
    add(c.name, () => (targets.length ? { ...newModel(), id: c.name, targets } : undefined))
  }

  for (const ref of b.apiKeys.flatMap(k => k.access?.allow ?? [])) {
    add(idOf(ref), () => served(ref))
  }

  const keys = new Set(file.keys.map(k => k.key))

  for (const k of b.apiKeys) {
    if (keys.has(k.key)) continue

    const isRestricted = !!k.access?.restricted
    const allowed = isRestricted ? k.access!.allow.map(idOf).filter(id => have.has(id)) : []

    // restricted to nothing this config has is nothing at all, not everything
    const models = isRestricted && allowed.length === 0 ? ['!*'] : allowed
    const key = { id: newID(), name: k.name, key: k.key, enabled: k.isActive, models }

    file.keys.push({ ...newKey(), ...key, note: k.note ?? '' })
  }

  return left
}

// custom is the preset a 9router node is closest to, with its address.
function custom(n: Node): Preset {
  const apis = n.type === 'anthropic-compatible' ? ['messages'] : [n.apiType ?? 'chat']
  return { ...preset('Custom HTTP')!, apis, baseURL: n.baseUrl }
}
