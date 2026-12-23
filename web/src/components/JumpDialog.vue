<template lang="pug">
q-dialog(:model-value="true" position="top" @hide="emit('done')")
  .jump
    q-input(
      v-model="find"
      placeholder="Jump to anything"
      autofocus
      borderless
      dense
      @keydown="move"
    )
      template(#prepend)
        q-icon(:name="symOutlinedSearch")
    .list(ref="list")
      a.item(
        v-for="(o, i) in shown"
        :key="`${o.hint} ${o.to}`"
        :class="{ on: i === at }"
        @click="go(o)"
        @mousemove="at = i"
      )
        q-icon(:name="o.icon")
        span.name {{ o.label }}
        span.dim.push {{ o.hint }}
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'
import { symOutlinedAdd, symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { opened, recent } from '@/recent'
import { clients } from '@/snippets'
import { chats, loadChats } from '@/stores/chat'
import { config, credentialsByName, modelsByName, type Model } from '@/stores/config'
import { strategies } from '@/strategies'

type Page = { to: string; label: string; icon: string }
type Place = { label: string; hint: string; to: string; icon: string; words?: string | undefined }

// What a page is looked for by, besides its name.
const WORDS: Record<string, string> = {
  '/': `base url snippet api keys client setup ${clients.map(c => c.name.toLowerCase()).join(' ')}`,
  '/log': 'requests history',
  '/analytics': 'cost spend usage tokens speed',
  '/quota': 'limits balance credits',
  '/settings': 'version listeners tls https certificates',
}

// The parts of pages worth going straight to: page, label, hash and words.
const PARTS = [
  ['/', 'Tailscale', 'tailscale', 'funnel tailnet'],
  ['/settings', 'Change password', 'password', ''],
  ['/settings', 'Require a key', 'require-key', ''],
  ['/settings', 'Keep the admin UI private', 'private', ''],
  ['/settings', 'Public URL', 'public-url', 'address domain'],
  ['/settings', 'Keep requests for', 'keep-requests', 'log days history retention'],
  ['/settings', 'Keep bodies', 'keep-bodies', 'log'],
  ['/settings', 'Bodies kept', 'bodies-kept', 'log'],
  ['/settings', 'Export the config', 'export', 'backup download'],
  ['/settings', 'Import a config or a 9router backup', 'import', 'restore upload'],
] as const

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

// A model goes by what it is shown as, and by what its targets are asked for, too.
function aliases({ meta, targets }: Model) {
  return [meta.name, ...targets.map(t => t.model)].join(' ').toLowerCase()
}

function strategyName(id: string) {
  return strategies.find(s => s.id === id)!.name.toLowerCase()
}

const places = computed(() => [
  made('New chat', '/chat'),
  made('New model', '/models?new'),
  made('Import models', '/models?import'),
  made('New credential', '/credentials?new'),
  made('New key', '/?new'),
  made('New policy', '/policies?new', strategies.map(s => s.name.toLowerCase()).join(' ')),
  made('Add tracker', '/quota?new'),
  ...props.pages.map(p => ({ ...p, hint: 'Page', words: WORDS[p.to] })),
  place('/log', 'Log', 'Failed requests', 'outcome', 'failed', 'errors failing failures'),
  ...modelsByName.value.map(m => place('/models', 'Model', m.id, 'model', m.id, aliases(m))),
  ...credentialsByName.value.map(c =>
    place('/credentials', 'Credential', c.name, 'id', c.id, c.baseURL.toLowerCase().split('://')[1])
  ),
  ...config.policies.map(p =>
    place('/policies', 'Policy', p.name, 'id', p.id, strategyName(p.strategy))
  ),
  ...config.trackers.map(t => part(['/quota', t.name, t.id, ''])),
  ...config.keys.map(k => place('/log', 'Key, its requests', k.name, 'key', k.id)),
  ...PARTS.map(part),
  ...chats.list.map(c => place('/chat', 'Chat', c.title, 'id', c.id)),
])

// With nothing typed, what was open lately comes first, save for what is open now.
const lately = computed(() => {
  const now = opened(router.currentRoute.value)
  const known = recent().map(to => places.value.find(p => p.to === to))

  return known.filter(p => p && p.to !== now) as Place[]
})

// What is typed may be an error, an address or anything else the log has.
function logged(text: string) {
  return place('/log', 'Log', `Search the log for “${text}”`, 'text', text)
}

// Every word typed is somewhere in the name, in what it is or in what else it is looked for by.
// A name that starts with the first word comes first, and one that has none of it last.
const shown = computed(() => {
  const words = find.value.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return [...new Set([...lately.value, ...places.value])].slice(0, 40)

  function rank({ label, hint, words: more = '' }: Place) {
    const said = `${label} ${hint}`.toLowerCase()
    if (!words.every(w => `${said} ${more}`.includes(w))) return -1
    if (label.toLowerCase().startsWith(words[0]!)) return 0

    return said.includes(words[0]!) ? 1 : 2
  }

  const found = places.value.filter(o => rank(o) >= 0)
  return [...found.sort((a, b) => rank(a) - rank(b)).slice(0, 40), logged(find.value.trim())]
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
