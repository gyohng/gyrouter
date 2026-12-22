<template lang="pug">
q-dialog(:model-value="true" position="top" @hide="emit('done')")
  .jump
    q-input(
      v-model="find"
      placeholder="Jump to a page, model, credential, policy or key"
      autofocus
      borderless
      dense
      @keydown="move"
    )
      template(#prepend)
        q-icon(:name="symOutlinedSearch")
    .list
      a.item(
        v-for="(o, i) in shown"
        :key="`${o.hint} ${o.label}`"
        :class="{ on: i === at }"
        @click="go(o)"
        @mousemove="at = i"
      )
        q-icon(:name="o.icon")
        span.ellipsis {{ o.label }}
        span.dim.push {{ o.hint }}
      .empty(v-if="!shown.length") Nothing by that name.
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { symOutlinedAdd, symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { opened, recent } from '@/recent'
import { config, credentialsByName, modelsByName } from '@/stores/config'

type Page = { to: string; label: string; icon: string }
type Place = { label: string; hint: string; to: string; icon: string }

// Everywhere one keystroke away: the pages, what each holds, and what can be made.
const props = defineProps<{ pages: Page[] }>()
const emit = defineEmits<{ done: [] }>()

const router = useRouter()

const find = ref(''),
  at = ref(0)

// A place on a page, opened by its query.
function place(page: string, hint: string, label: string, name: string, id: string): Place {
  const icon = props.pages.find(p => p.to === page)!.icon
  return { label, hint, to: `${page}?${name}=${encodeURIComponent(id)}`, icon }
}

function made(label: string, to: string): Place {
  return { label, hint: 'New', to, icon: symOutlinedAdd }
}

const places = computed(() => [
  made('New model', '/models?new'),
  made('Import models', '/models?import'),
  made('New credential', '/credentials?new'),
  made('New key', '/?new'),
  made('New policy', '/policies?new'),
  ...props.pages.map(p => ({ ...p, hint: 'Page' })),
  ...modelsByName.value.map(m => place('/models', 'Model', m.id, 'model', m.id)),
  ...credentialsByName.value.map(c => place('/credentials', 'Credential', c.name, 'id', c.id)),
  ...config.policies.map(p => place('/policies', 'Policy', p.name, 'id', p.id)),
  ...config.keys.map(k => place('/log', 'Key, its requests', k.name, 'key', k.id)),
])

// With nothing typed, what was open lately comes first, save for what is open now.
const lately = computed(() => {
  const now = opened(router.currentRoute.value)
  const known = recent().map(to => places.value.find(p => p.to === to))

  return known.filter(p => p && p.to !== now) as Place[]
})

// Every word typed is somewhere in the name or what it is; a name that starts with the first
// word comes first.
const shown = computed(() => {
  const words = find.value.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return [...new Set([...lately.value, ...places.value])].slice(0, 40)

  const fits = (o: Place) => words.every(w => `${o.label} ${o.hint}`.toLowerCase().includes(w))
  const starts = (o: Place) => (o.label.toLowerCase().startsWith(words[0]!) ? 0 : 1)

  const list = places.value.filter(fits)
  return list.sort((a, b) => starts(a) - starts(b)).slice(0, 40)
})

watch(find, () => (at.value = 0))

function move(e: KeyboardEvent) {
  const n = shown.value.length
  if (e.key === 'ArrowDown') at.value = (at.value + 1) % n
  else if (e.key === 'ArrowUp') at.value = (at.value - 1 + n) % n
  else if (e.key === 'Enter' && n) go(shown.value[at.value]!)
  else return

  e.preventDefault()
}

function go(o: Place) {
  void router.push(o.to)
  emit('done')
}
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
  height: 34px
  padding: 0 10px
  border-radius: var(--radius)
  color: var(--ink)
  cursor: pointer

  .q-icon
    font-size: 18px
    color: var(--ink-3)

  > .dim
    font-size: 12px

  &.on
    background: var(--well)

.empty
  padding: 16px 10px
  color: var(--ink-3)
</style>
