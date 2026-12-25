<template lang="pug">
q-dialog(:model-value="true" aria-label="Jump" position="top" @hide="emit('done')")
  .jump
    q-input(
      v-model="find"
      placeholder="Jump to anything"
      role="combobox"
      aria-controls="jump-list"
      aria-expanded="true"
      :aria-activedescendant="`jump-${at}`"
      autofocus
      borderless
      dense
      @keydown="move"
    )
      template(#prepend)
        q-icon(:name="symOutlinedSearch")
    #jump-list.list(ref="list" role="listbox" aria-label="Places")
      router-link.item(
        v-for="(o, i) in shown"
        :id="`jump-${i}`"
        :key="`${o.hint} ${o.to}`"
        :to="o.to"
        :class="{ on: i === at }"
        role="option"
        :aria-selected="i === at"
        tabindex="-1"
        @click="emit('done')"
        @mousemove="at = i"
      )
        q-icon(:name="o.icon")
        span.name {{ o.label }}
        span.dim.push {{ o.hint }}
    .keys.hint
      span(v-for="[keys, does] in SHORTCUTS" :key="keys")
        kbd {{ keys }}
        | {{ does }}
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { symOutlinedAdd, symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { chord } from '@/chord'
import { has } from '@/find'
import { groups } from '@/presets'
import { opened, recent } from '@/recent'
import { clients } from '@/snippets'
import { chats, loadChats } from '@/stores/chat'
import { aliases, config, credentialsByName, keysByName, modelsByName } from '@/stores/config'
import { strategies } from '@/strategies'

type Page = { to: string; label: string; icon: string }
type Place = { label: string; hint: string; to: string; icon: string; words?: string | undefined }

// What a page is looked for by, besides its name.
const WORDS: Record<string, string> = {
  '/': `base url snippet api keys client setup`,
  '/log': 'requests history',
  '/analytics': 'usage tokens statistics',
  '/quota': 'limits balance credits',
  '/settings': 'version listeners tls https certificates',
  '/about': 'version build author copyright github',
  '/models': 'folder combo combine discover effort thinking context price',
  '/credentials': 'accounts providers connections subscription test proxy headers sandbox',
  '/policies': 'fallback routing load balancing retry timeout cooldown',
  '/chat': 'conversation playground',
}

const presets = groups.flatMap(g => g.presets),
  vendors = presets.map(p => `${p.name} ${p.also ?? ''}`.toLowerCase()).join(' ')

// The parts of pages worth going straight to: page, label, hash and words.
const PARTS = [
  ['/', 'Tailscale', 'tailscale', 'funnel tailnet'],
  ['/settings', 'Change password', 'password', ''],
  ['/settings', 'Require a key', 'require-key', ''],
  ['/settings', 'Keep the admin UI private', 'private', ''],
  ['/settings', 'Opt out of telemetry and training', 'opt-out', 'privacy data tracking'],
  ['/settings', 'Public URL', 'public-url', 'address domain'],
  ['/settings', 'Keep requests for', 'keep-requests', 'log days history retention delete disk'],
  ['/settings', 'Keep bodies', 'keep-bodies', 'log'],
  ['/settings', 'Bodies kept', 'bodies-kept', 'log'],
  ['/settings', 'Export the config', 'export', 'backup download'],
  ['/settings', 'Import a config or a 9router backup', 'import', 'restore upload'],
] as const

const SHORTCUTS = [
  [chord('K'), 'jump'],
  ['/', 'find'],
  [chord('S'), 'save'],
  [chord('↩'), 'test a model'],
  [chord('Z'), 'undo'],
]

// Everywhere one keystroke away: the pages, what each holds, and what can be made.
const props = defineProps<{ pages: Page[] }>()
const emit = defineEmits<{ done: [] }>()

const router = useRouter()

const list = useTemplateRef<HTMLElement>('list')

const find = ref(''),
  at = ref(0)

// A place on a page, opened by its query.
function place(
  page: string,
  hint: string,
  label: string,
  name: string,
  id: string,
  words = ''
): Place {
  const icon = props.pages.find(p => p.to === page)!.icon
  return { label, hint, to: `${page}?${name}=${encodeURIComponent(id)}`, icon, words }
}

function part([page, label, hash, words]: readonly [string, string, string, string]): Place {
  const { icon, label: hint } = props.pages.find(p => p.to === page)!
  return { label, hint, to: `${page}#${hash}`, icon, words }
}

function made(label: string, to: string, words = ''): Place {
  return { label, hint: 'New', to, icon: symOutlinedAdd, words: `add create ${words}` }
}

function strategyName(id: string) {
  return strategies.find(s => s.id === id)!.name.toLowerCase()
}

const places = computed(() => [
  made('New chat', '/chat'),
  made('New model', '/models?new', 'combo alias'),
  made('Import models', '/models?import'),
  made(
    'New credential',
    '/credentials?new',
    `account provider subscription sign in login ${vendors}`
  ),
  made('New key', '/?new', 'virtual budget rate limit user allow'),
  made('New policy', '/policies?new', strategies.map(s => s.name.toLowerCase()).join(' ')),
  made('Add tracker', '/quota?new'),
  ...props.pages.map(p => ({ ...p, hint: 'Page', words: WORDS[p.to] })),
  place('/log', 'Log', 'Failed requests', 'outcome', 'failed', 'errors failing failures'),
  place('/analytics', 'Analytics', 'Cost', 'metric', 'cost', 'spending money'),
  place('/analytics', 'Analytics', 'Speed', 'metric', 'speed', 'slow latency tokens per second'),
  ...modelsByName.value.map(m =>
    place('/models', 'Model', m.id, 'model', m.id, aliases(m).toLowerCase())
  ),
  ...credentialsByName.value.map(c =>
    place('/credentials', 'Credential', c.name, 'id', c.id, c.baseURL.toLowerCase().split('://')[1])
  ),
  ...config.policies.map(p =>
    place('/policies', 'Policy', p.name, 'id', p.id, strategyName(p.strategy))
  ),
  ...config.trackers.map(t => part(['/quota', t.name, t.id, 'balance limits credits'])),
  ...keysByName.value.flatMap(({ id, name, note }) => {
    const about = note.toLowerCase()
    return [
      place(
        '/',
        'Key',
        name,
        'key',
        id,
        `limits models access rate daily disable virtual budget ${about}`
      ),
      place('/log', 'Key, its requests', name, 'key', id, `log ${about}`),
      place('/analytics', 'Key, its usage', name, 'key', id, `tokens cost ${about}`),
    ]
  }),
  ...(config.models.length ? clients : []).map(({ name }) =>
    place('/', 'Snippet', name, 'client', name, 'setup config')
  ),
  ...PARTS.map(part),
  ...chats.list.map(c => place('/chat', 'Chat', c.title, 'id', c.id)),
])

// With nothing typed, what was open lately comes first, save for what is open now.
const lately = computed(() => {
  const now = opened(router.currentRoute.value)
  const known = recent().map(to => places.value.find(p => p.to === to))

  return known.filter(p => p && p.to !== now) as Place[]
})

// What is typed may be an error, an address or anything else the log has, or said in a chat.
function within(text: string) {
  const log = place('/log', 'Log', `Search the log for “${text}”`, 'text', text),
    said = place('/chat', 'Chat', `Search the chats for “${text}”`, 'find', text)

  return chats.list.length ? [log, said] : [log]
}

// Every word typed is somewhere in the name, in what it is or in what else it is looked for by.
// The very name typed comes first, then one that starts with the first word, and one that has none
// of it last, save for the pages. A plural is looked for as the one.
const shown = computed(() => {
  const typed = find.value.toLowerCase().split(/\s+/).filter(Boolean),
    words = typed.map(w => (w.length > 3 ? w.replace(/s$/, '') : w))
  if (!words.length) return [...new Set([...lately.value, ...places.value])].slice(0, 40)

  function rank({ label, hint, words: more = '' }: Place) {
    const said = `${label} ${hint}`.toLowerCase()
    if (!words.every(w => has(`${said} ${more}`, w))) return -1

    const name = label.toLowerCase()
    if (name === typed.join(' ')) return 0
    if (name.startsWith(words[0]!)) return 1

    return hint === 'Page' || has(said, words[0]!) ? 2 : 3
  }

  const found = places.value.filter(o => rank(o) >= 0)
  return [...found.sort((a, b) => rank(a) - rank(b)).slice(0, 40), ...within(find.value.trim())]
})

// The chats may come late: what is lit stays lit as they move it down.
watch([shown, find], ([now, words], [was, before]) => {
  const lit = was[at.value]?.to
  const kept = words === before ? now.findIndex(p => p.to === lit) : 0
  at.value = Math.max(0, kept)
})

function move(e: KeyboardEvent) {
  const n = shown.value.length
  if (!n) return

  if (e.key === 'ArrowDown') at.value = (at.value + 1) % n
  else if (e.key === 'ArrowUp') at.value = (at.value - 1 + n) % n
  else if (e.key === 'Enter') go(shown.value[at.value]!)
  else return

  e.preventDefault()
  void nextTick(() => list.value?.querySelector('.on')?.scrollIntoView({ block: 'nearest' }))
}

function go(o: Place) {
  void router.push(o.to)
  emit('done')
}

void loadChats().catch(() => {}) // without them there is still the rest
</script>

<style lang="sass" scoped>
.jump
  width: min(560px, 92vw)
  margin-top: 12vh
  border-radius: 14px !important // Quasar squares the top of a dialog held to the top
  background: var(--white)
  box-shadow: var(--shadow)
  overflow: hidden

  > .q-field
    padding: 4px 14px
    border-bottom: 1px solid var(--line)
    font-size: 15px

.list
  max-height: 50vh
  padding: 6px
  overflow: auto

.keys
  display: flex
  flex-wrap: wrap
  gap: 4px 16px
  padding: 8px 16px
  border-top: 1px solid var(--line)

  kbd
    margin-right: 5px
    font: inherit
    color: var(--ink)

  @media (hover: none)
    display: none

.item
  display: flex
  align-items: center
  gap: 10px
  min-height: 34px
  padding: 6px 10px
  border-radius: var(--radius)
  color: var(--ink)
  cursor: pointer

  .q-icon
    font-size: 18px
    color: var(--ink-3)

  .name
    overflow-wrap: anywhere

  > .dim
    flex: none
    font-size: 12px

  &.on
    background: var(--well)
</style>
