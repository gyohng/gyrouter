import { computed, reactive, ref } from 'vue'
import { api } from '@/api/http'
import { fits } from '@/find'

// The quirks of an endpoint. Every one left out is the ordinary behaviour.
export type Compat = {
  thinking?: string
  maxTokens?: string
  cacheTTL?: string
  noDeveloper?: boolean
  noStreamUsage?: boolean
  replayReasoning?: boolean
  noAutoCache?: boolean
  cacheControl?: boolean
  promptCacheKey?: boolean
  noPipe?: boolean
}

// JSON merged into the outgoing body, by the kind of request.
export type Extra = Record<string, Record<string, unknown>>

// level → what to send upstream, and `default` for a client that says nothing
export type Efforts = Record<string, string>
export const LEVELS = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']

// Where a credential that signs in does so: an RFC 8628 device flow. The tokens stay on the
// server; the page only learns until when they last.
export type OAuth = {
  deviceURL: string
  tokenURL: string
  clientID: string
  scope?: string
  expires?: string // while signed in
}

export type Credential = {
  id: string
  name: string
  preset: string
  method: string // http | cli | acp | tmux | script

  apis: string[] // preferred first
  baseURL: string
  auth: string // key | oauth
  key: string
  oauth?: OAuth
  proxy: string

  command: string
  driver: string // cli: whose CLI it is
  ready: string // tmux: a pattern of the idle prompt
  dir: string // the process's home
  env: string // KEY=value per line
  sandbox: string
  image: string // sandbox docker: what to run it in
  tools?: boolean // cli, acp: it may use its own

  headers: string
  extra: Extra
  compat: Compat
  limit: number
  shared?: boolean // its quota and rate limits are the account's, not each model's
  parked?: boolean // kept with all its targets, and not asked
}

// A credential with an upstream model name, or another model.
export type Target = {
  credential?: string
  model?: string
  use?: string
  parked?: boolean // kept in the list, and not tried
  weight?: number // its part of the requests where they are weighted; none is 1
  limit?: number // how many requests at once it takes; the credential's own limit holds too

  extra: Extra
  compat: Compat
  efforts: Efforts
}

export type Meta = {
  name: string
  kind: string
  context: number
  maxOutput: number
  input: string[]
  output: string[]
  reasoning: boolean
  tools: boolean
  price: { input: number; output: number; cacheRead: number; cacheWrite: number }
  extra?: Record<string, unknown> // merged into the /v1/models entry
}

export type Model = {
  id: string
  policy: string
  targets: Target[]
  efforts: Efforts
  meta: Meta
  hidden: boolean
  created: number
}

export type Policy = {
  id: string
  name: string
  strategy: string
  retries: number
  attempts?: number
  backoff: string
  probe: string
  wait: string
  firstByte: string
  idle: string
  probeAside?: boolean
  roam?: boolean // a conversation is not kept on the target that answered it
  stay?: boolean // it is, by failover, which does not by itself
}

export type Key = {
  id: string
  name: string
  key: string
  enabled: boolean
  models: string[]
  note: string
  rate: number // requests a minute; 0 for no limit
  daily: number // tokens a day; 0 for no limit
}

// covers tells whether a pattern of a key's, without its !, is for a model.
export function covers(pattern: string, model: string) {
  const plain = pattern.replace(/[.+?^${}()|[\]\\]/g, '\\$&').replaceAll('*', '.*')
  return new RegExp(`^${plain}$`).test(model)
}

// allows is the server's Key.Allows: ids and globs, where * is any run of characters and a
// leading ! denies; a list that allows nothing by name allows the rest.
export function allows(k: Key, model: string) {
  const fits = (p: string) => covers(p, model)

  const named = k.models.filter(p => !p.startsWith('!'))
  if (k.models.some(p => p.startsWith('!') && fits(p.slice(1)))) return false

  return !named.length || named.some(fits)
}

// allowing is a key that may use a model as well, unless a pattern for more than it is in the way.
export function allowing(k: Key, model: string): Key | undefined {
  const models = k.models.filter(p => p !== `!${model}`)
  const all = [
    { ...k, models },
    { ...k, models: [...models, model] },
  ]

  return all.find(k => allows(k, model))
}

// One tile on the Quota page: what a credential's account says of its own limits.
export type Tracker = {
  id: string
  name: string
  credential: string
  kind: string
  command?: string // kind script: what prints the reading

  // kind url: where to ask, and where in the answer the figures are
  url?: string
  left?: string
  used?: string
  limit?: string
  unit?: string
}

export type Settings = {
  publicURL: string
  requireKey: boolean
  privateAdmin: boolean
  optOut: boolean
  tailscale: { enabled: boolean; hostname: string; funnel: boolean }
  log: { bodies: boolean; days: number; bodyRows: number }
}

type Told = Meta & { efforts: Efforts }

export const DEFAULT_POLICY = 'default'

export const config = reactive({
  loaded: false,
  settings: {} as Settings,
  credentials: [] as Credential[],
  models: [] as Model[],
  policies: [] as Policy[],
  keys: [] as Key[],
  trackers: [] as Tracker[],
  gone: {} as Record<string, string>, // the names of deleted keys and credentials
  kinds: {} as Record<string, string>, // what each model is for, worked out where not set
  combos: {} as Record<string, Told>, // what clients are told of them: often a member's
})

// The server leaves out whatever is zero. These are the zeros, and what a new one starts as.

export function newCredential(): Credential {
  return {
    id: '',
    name: '',
    preset: '',
    method: 'http',
    apis: [],
    baseURL: '',
    auth: 'key',
    key: '',
    proxy: '',
    command: '',
    driver: '',
    ready: '',
    dir: '',
    env: '',
    sandbox: '',
    image: '',
    headers: '',
    extra: {},
    compat: {},
    limit: 0,
  }
}

export function newTarget(): Target {
  return { extra: {}, compat: {}, efforts: {} }
}

// Where the models of a credential are filed unless said otherwise: with the last of them that
// goes by its upstream's name and is in a folder, one near the open folder first, or in one by the
// credential's.
export function folderFor(credential: string, near?: string | null) {
  const ownOf = ({ targets: [first] }: Model) =>
    first?.credential === credential && first.model ? filed('', first.model) : ''

  const own = config.models.filter(m => ownOf(m) && `/${m.id}`.endsWith(`/${ownOf(m)}`)),
    last =
      own.findLast(m => near && m.id === `${near}/${ownOf(m)}`) ??
      own.findLast(m => near && m.id.startsWith(`${near}/`)) ??
      own.findLast(m => m.id !== ownOf(m)) ??
      own.at(-1)
  if (last) return last.id.slice(0, -ownOf(last).length - 1)

  const name = credentialOf(credential)?.name ?? ''
  const plain = name
    .toLowerCase()
    .normalize('NFD')
    .replace(/([a-z])\p{M}+/gu, '$1') // no accents
  return plain
    .normalize('NFC')
    .replace(/[^\p{L}\p{M}\p{N}]+/gu, '-')
    .replace(/^-|-$/g, '')
}

// What a model is called in a folder. A family of models, one for each level, is one named without
// the level; and Google puts models/ before every name.
export function filed(folder: string, upstream: string) {
  const name = upstream
    .replace(/^models\//, '')
    .replace('-{effort}', '')
    .replace(/[\s*!\\]+/g, '-')
  const parts = `${folder}/${name}`.split('/')

  return parts.filter(p => !['', '.', '..'].includes(p)).join('/')
}

// Google lists its names after models/, and Ollama with the :latest that nobody types.
export function bare(name: string) {
  return name.replace(/^models\//, '').replace(/:latest$/, '')
}

export function newModel(): Model {
  const price = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 }

  return {
    id: '',
    policy: '',
    targets: [],
    efforts: {},
    meta: {
      name: '',
      kind: '',
      context: 0,
      maxOutput: 0,
      input: [],
      output: [],
      reasoning: false,
      tools: false,
      price,
    },
    hidden: false,
    created: 0,
  }
}

// A new policy has the waits and retries of the default one.
export function newPolicy(): Policy {
  const name = unused('Failover', config.policies)
  return { ...clone(policyOf(newModel())), id: '', name, strategy: 'failover' }
}

export function newKey(): Key {
  return { id: '', name: '', key: '', enabled: true, models: [], note: '', rate: 0, daily: 0 }
}

type Sent = {
  credentials: Partial<Credential>[]
  models: (Partial<Model> & { targets: Partial<Target>[] })[]
  keys: Partial<Key>[]
  kinds: Record<string, string>
  combos: Record<string, Partial<Told>>
  gone: Record<string, string>
}

let asked = 0,
  shown = 0

export async function loadConfig() {
  const mine = ++asked
  const sent = await api<Sent>('/config')

  // Saves in quick succession each ask again, and an older answer may come last.
  if (mine < shown) return
  shown = mine

  const models = sent.models.map(m => {
    const blank = newModel(),
      meta = metaOf(m.meta)

    return { ...blank, ...m, meta, targets: m.targets.map(t => ({ ...newTarget(), ...t })) }
  })

  Object.assign(config, sent, {
    credentials: sent.credentials.map(c => ({ ...newCredential(), ...c })),
    keys: sent.keys.map(k => ({ ...newKey(), ...k })),
    models,
    kinds: byID(Object.entries(sent.kinds)),
    gone: byID(Object.entries(sent.gone)),
    combos: byID(Object.entries(sent.combos).map(([id, m]) => [id, toldOf(m)])),
    loaded: true,
  })
}

// byID holds nothing but its entries: a model may be named constructor.
function byID<T>(entries: [string, T][]) {
  return Object.assign(Object.create(null), Object.fromEntries(entries)) as Record<string, T>
}

function metaOf(sent?: Partial<Meta>): Meta {
  const { meta } = newModel()
  return { ...meta, ...sent, price: { ...meta.price, ...sent?.price } }
}

const toldOf = (sent: Partial<Told>): Told => ({ ...metaOf(sent), efforts: sent.efforts ?? {} })

// told is what clients are told of a model.
export function told(m: Model): Told {
  return config.combos[m.id] ?? { ...m.meta, efforts: m.efforts }
}

// finals counts the changes that offer no Undo. One that was offered before them works no more.
export const finals = ref(0)

// finish follows such a change.
export async function finish() {
  finals.value++
  await loadConfig()
}

// A password given with the settings becomes the new one.
export async function saveSettings(settings: Settings, password?: string) {
  await api('/settings', { ...settings, password }, 'PUT')
  await finish()
}

// The config file as it is kept, secrets included; what is not listed here passes through.
export type ConfigFile = { credentials: Credential[]; models: Model[]; keys: Key[] }

// The file leaves out what is blank.
export async function exportConfig() {
  const file = await api<ConfigFile>('/export')
  return { ...file, credentials: file.credentials.map(c => ({ ...newCredential(), ...c })) }
}

// What deletes, replaces or changes many at once answers with how to undo it, which the server
// refuses once anything else has changed.
async function undoable({ undo }: { undo: string }) {
  await loadConfig()

  return async () => {
    await api(`/undo/${undo}`, {})
    await loadConfig()
  }
}

// importConfig puts a whole config, as exported, in place of this one.
export async function importConfig(file: unknown) {
  return undoable(await api('/import', file))
}

type Listed = { credentials: Credential; policies: Policy; keys: Key; trackers: Tracker }

// save stores a credential, policy, key or tracker — a new one when it has no id yet — and
// answers with its id.
export async function save<K extends keyof Listed>(kind: K, item: Listed[K]) {
  let id = item.id

  if (id) await api(`/${kind}/${id}`, item, 'PUT')
  else id = (await api<Listed[K]>(`/${kind}`, item)).id

  await finish()
  return id
}

// reorder stores a list in a new order, given as its ids. The page shows that order already, so
// one that is refused gives way to the server's.
export async function reorder(kind: keyof Listed, ids: string[]) {
  try {
    await api(`/${kind}`, ids, 'PUT')
    finals.value++
  } finally {
    await loadConfig()
  }
}

export async function remove(kind: keyof Listed, id: string) {
  return undoable(await api(`/${kind}/${id}`, undefined, 'DELETE'))
}

function pathOf(id: string) {
  return id.split('/').map(encodeURIComponent).join('/')
}

// A model's id is its name, so the id it had says which one to replace.
export async function saveModel(model: Model, was?: string) {
  if (was) await api(`/models/${pathOf(was)}`, model, 'PUT')
  else await api('/models', [model])

  await finish()
}

export async function removeModels(ids: string[]) {
  return undoable(await api('/models', ids, 'DELETE'))
}

// assign puts models on a policy, or on the default one for '', or hides them or shows them again.
export async function assign(models: string[], to: { policy: string } | { hidden: boolean }) {
  return undoable(await api('/assign', { models, ...to }))
}

type Discovered = { undo?: string; filled: string[]; unknown: string[]; refusal?: string }

// discover fills in what models leave unsaid from their upstreams and models.dev. With nothing
// to fill in there is nothing to undo.
export async function discover(models: string[]) {
  const { undo, ...found } = await api<Discovered>('/discover', models)
  return { ...found, back: undo ? await undoable({ undo }) : undefined }
}

// alias gives a model one more name, for the same keys.
export async function alias(id: string, of: string) {
  return undoable(await api('/alias', { id, of }))
}

// A model goes by what it is shown as, what its targets are and how it is marked, too.
export function aliases({ id, hidden, meta, targets }: Model) {
  const mark = targets.some(t => t.use) ? 'combo' : config.kinds[id]
  return [meta.name, mark, hidden ? 'hidden' : '', ...targets.map(t => t.use ?? t.model)].join(' ')
}

// isNamed is whether a search finds a model: by its names, or by an account that serves it when
// all that is typed is in that.
export function isNamed(m: Model, typed: string) {
  const isBy = (t: Target) => fits(credentialOf(t.credential)?.name ?? '', typed)
  return fits(`${m.id} ${aliases(m)}`, typed) || m.targets.some(isBy)
}

// nameOf is what a target asks for: an upstream's model, or another model here.
export function nameOf(t: Target) {
  return t.use || t.model || ''
}

export function asksFor(t: Target, credential: string, name: string) {
  return (t.credential ?? '') === credential && nameOf(t) === name
}

// asks finds a model's target for a model by a credential, or by '' for another model here.
export function asks(m: Model, credential: string, name: string) {
  return m.targets.some(t => asksFor(t, credential, name))
}

// retarget has every model that asks the credentials for one model ask for another.
// was and now are the model that went first: what the others had in common with it follows too.
export async function retarget(
  credentials: string[],
  from: string,
  to: string,
  was: Model,
  now: Model
) {
  return undoable(await api('/retarget', { credentials, from, to, was, now }))
}

// Models are moved to a folder, or to the top level for '', and what names them follows.
export async function moveModels(models: string[], to: string) {
  return undoable(await api('/move', { models, to }))
}

// A folder is renamed with all that is in it, and what names its models follows.
export async function renameFolder(path: string, to: string) {
  return undoable(await api(`/folders/${pathOf(path)}`, { to }, 'PUT'))
}

// addModels makes several models, or none where one of them is refused.
export async function addModels(models: Model[]) {
  return undoable(await api('/models', models))
}

// joinModels does the same, but gives the targets of one that exists to it, after its own.
export async function joinModels(models: Model[]) {
  return undoable(await api('/models?join', models))
}

// unused is a name for one more of these: "Codex", or "Codex 2" where that is taken.
export function unused(name: string, others: { name: string }[]) {
  const stem = name.replace(/ \d+$/, '')
  const isTaken = (s: string) => others.some(o => o.name === s)

  let n = 1
  while (isTaken(name)) name = `${stem} ${++n}`
  return name
}

// clone copies something out of the config, to be edited and saved or thrown away. It is all JSON,
// and structuredClone throws at the proxies a form may have got into itself.
export function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T
}

// glm/glm-5.4 lives in glm; a model without a slash lives at the top, in ''.
export function folderOf(id: string) {
  return id.slice(0, Math.max(id.lastIndexOf('/'), 0))
}

// The lists are kept as things were added. These are for finding one among many: by name.
export const byName = new Intl.Collator('en', { numeric: true }).compare

export const modelsByName = computed(() => config.models.toSorted((a, b) => byName(a.id, b.id)))

// Those a chat can be held with.
export const talks = computed(() =>
  modelsByName.value.filter(m => (config.kinds[m.id] || 'chat') === 'chat')
)

export const credentialsByName = computed(() =>
  config.credentials.toSorted((a, b) => byName(a.name, b.name))
)

export const keysByName = computed(() => config.keys.toSorted((a, b) => byName(a.name, b.name)))

// A page asks for these by the thousand.
const credentialsById = computed(() => new Map(config.credentials.map(c => [c.id, c]))),
  modelsById = computed(() => new Map(config.models.map(m => [m.id, m])))

export function credentialOf(id = '') {
  return credentialsById.value.get(id)
}

// The log names keys and credentials by id, and either may be gone from the config by now.
function goneName(id: string) {
  if (!id) return id // nobody's key
  return `${config.gone[id] || id} (deleted)`
}

export function credentialName(id: string) {
  return credentialOf(id)?.name ?? goneName(id)
}

// What the log has under a key that is nobody's: what Chat and the tests of these pages ask, and
// what this machine asks without one.
const KEYLESS = [
  { value: 'admin', label: 'Chat & tests' },
  { value: 'anonymous', label: 'No key' },
]

export const keyChoices = computed(() => [
  ...keysByName.value.map(k => ({ value: k.id, label: k.name })),
  ...KEYLESS,
])

export function keyName(id: string) {
  return keyChoices.value.find(k => k.value === id)?.label ?? goneName(id)
}

export function modelOf(id = '') {
  return modelsById.value.get(id)
}

export function hasPrice(id: string) {
  return Object.values(modelOf(id)?.meta.price ?? {}).some(Boolean)
}

// isPaid is whether a model is paid for by the token at an account: one with a key, that is not
// a coding plan's.
export function isPaid(credential: string, model: string) {
  const c = credentialOf(credential),
    isKeyed = c?.method === 'http' && c.auth === 'key' && !!c.key

  if (!isKeyed || /\/coding\b/.test(c.baseURL)) return false

  const targets = modelOf(model)?.targets ?? []
  return !targets.some(t => t.credential === credential && t.model?.endsWith(':free'))
}

export function policyOf(m: Model) {
  return config.policies.find(p => p.id === (m.policy || DEFAULT_POLICY))!
}

// A target is not tried when it is parked, by itself or with its credential.
export function isParked(t: Target) {
  return !!(t.parked || credentialOf(t.credential)?.parked)
}

// The models with a target on the credential.
export function usersOf(credential: string) {
  return users.value.get(credential) ?? []
}

const users = computed(() => {
  const by = new Map<string, Model[]>()

  for (const m of config.models)
    for (const id of new Set(m.targets.flatMap(t => t.credential || [])))
      if (!by.get(id)?.push(m)) by.set(id, [m])

  return by
})

// placeOf is an address by which two at the same place are told: Kimi answers the same accounts
// overseas and in China.
export function placeOf(baseURL: string) {
  return baseURL.replace(/\bkimi\.com(?=[:/]|$)/, 'kimi.ai')
}

// isPeer is whether two credentials are different accounts at the same place.
export function isPeer(c: Credential, own?: Credential) {
  if (!own || c.id === own.id) return false

  // a CLI is the same program however it is run
  const programOf = (c: Credential) => c.driver || `${c.method} ${c.command}`
  return placeOf(c.baseURL) === placeOf(own.baseURL) && programOf(c) === programOf(own)
}

// peersOf is the peers of a credential that models already use.
export function peersOf(id: string) {
  const own = credentialOf(id)
  return config.credentials.filter(c => isPeer(c, own) && usersOf(c.id).length)
}

// goneWith is the models that go with a credential or with models: those with no other target, and
// in turn those that use nothing else.
export function goneWith(credential: string, models: string[] = []) {
  const gone = new Set(models)
  const isGone = (t: Target) => t.credential === credential || gone.has(t.use ?? '')

  for (let n = -1; n !== gone.size;) {
    n = gone.size
    for (const m of config.models) if (m.targets.every(isGone)) gone.add(m.id)
  }

  return gone
}

// tollOf says what else goes with a credential or with models, which others lose a target, and
// which keys their last model. asked: when those that go with it were last asked for
export function tollOf(credential: string, models: string[] = [], asked = '') {
  const gone = goneWith(credential, models)
  const isGone = (t: Target) => t.credential === credential || gone.has(t.use ?? '')
  const isOut = (t: Target): boolean =>
    isGone(t) || isParked(t) || (!!t.use && modelOf(t.use)!.targets.every(isOut))

  const others = config.models.filter(m => !gone.has(m.id) && m.targets.some(isGone))
  const lost = [...gone].filter(id => !models.includes(id)),
    said = []

  if (lost.length) said.push(` With no other target, these go too: ${some(lost)}.${asked}`)

  const isSilent = (m: Model) => m.targets.every(isOut),
    silent = others.filter(isSilent).map(m => m.id),
    poorer = others.filter(m => !isSilent(m)).map(m => m.id)
  if (silent.length) said.push(` Only parked targets are left for these: ${some(silent)}.`)
  if (poorer.length) said.push(` These lose a target: ${some(poorer)}.`)

  const left = config.models.filter(m => !gone.has(m.id))
  const isStranded = (k: Key) =>
    config.models.some(m => allows(k, m.id)) && !left.some(m => allows(k, m.id))
  const keys = left.length ? config.keys.filter(isStranded).map(k => k.name) : []

  if (keys.length) said.push(` These keys are left with no model: ${some(keys)}.`)

  // named one by one, it is missed; by a folder or a pattern, it is one of many
  const isMissed = (k: Key) => !keys.includes(k.name) && k.models.some(p => gone.has(p))
  const missing = left.length ? config.keys.filter(isMissed).map(k => k.name) : []
  if (missing.length) said.push(` These keys lose a model: ${some(missing)}.`)

  return said.join('')
}

// The first few of many names; quotes tell where one with a comma in it ends.
export function some(names: string[]) {
  const more = names.length - 5,
    first = names.slice(0, 5).map(n => (n.includes(',') ? `“${n}”` : n))
  return first.join(', ') + (more > 0 ? ` and ${more} more` : '')
}

// A hello tells nothing of a model for images or speech: its next request is the test.
export function canTry(m: Model) {
  return ['', 'chat', 'embedding'].includes(config.kinds[m.id] ?? '')
}

// The name of a model at a credential's upstream that a model here uses, not parked, and that can
// be tried, or '' for none.
export function usedAt(credential: string) {
  const used = usersOf(credential)
    .filter(canTry)
    .flatMap(m => m.targets)
  return used.find(t => t.credential === credential && !t.parked)?.model ?? ''
}

// The kinds of request a credential can be sent, each with extra JSON of its own.
export function kindsOf(c?: Credential) {
  return [...(c?.apis ?? []), 'embeddings', 'images', 'audio']
}

// The quirks that are set, as they are written: "thinking: toggle", "replayReasoning".
export function quirks(c: Compat) {
  const set = Object.entries(c).filter(([, v]) => v)
  return set.map(([k, v]) => (v === true ? k : `${k}: ${v}`))
}
