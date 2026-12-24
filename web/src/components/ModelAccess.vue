<template lang="pug">
.field.loose
  span.label Model access
  q-btn-toggle.seg(
    v-model="access"
    :options="choices"
    unelevated
    toggle-color="white"
    toggle-text-color="dark"
  )

  template(v-if="access !== 'all'")
    q-input(
      v-if="all.length > 10"
      v-model="find"
      placeholder="Find a model or a folder"
      :autofocus="Screen.width > 760 && !named.length"
      outlined
      dense
      @keydown.enter.prevent="tickFirst"
      @keydown.esc="clearFind"
    )
      template(#prepend)
        q-icon(:name="symOutlinedSearch")
    q-tree.box.access(
      :expanded="find ? folders : expanded"
      :nodes="nodes"
      :filter="find"
      :filter-method="isFound"
      no-results-label="Nothing by that name."
      :ticked="ticked"
      node-key="key"
      tick-strategy="strict"
      no-connectors
      dense
      @update:expanded="find || (expanded = $event)"
      @update:ticked="tick"
    )
      template(#default-header="{ node }")
        span {{ node.label }}
        span.count(v-if="node.children") {{ node.count }}
        span.chip(v-if="node.isCombo") combo

    label.field(
      @focusout.capture="enter"
      @keydown.meta.s.capture="enter"
      @keydown.ctrl.s.capture="enter"
    )
      span.label As patterns
      q-select(
        v-model="named"
        multiple
        use-chips
        use-input
        new-value-mode="add-unique"
        hide-dropdown-icon
        hide-bottom-space
        outlined
        dense
        :rules="[v => v.length > 0 || 'Tick a model, or choose All models: none would allow every one']"
      )
      span.hint.idle(v-if="idle.length") No model is called #[span.mono {{ idle.join(', ') }}] now.
      span.hint(v-if="access === 'but'") A model added later is allowed, unless it is in a ticked folder, #[span.mono folder/*]. You can type patterns: #[span.mono *] stands for anything.
      span.hint(v-else) A ticked folder, #[span.mono folder/*], includes models added to it later. You can type patterns: #[span.mono *] stands for anything, a leading #[span.mono !] denies.
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { Screen } from 'quasar'
import { symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { exactFirst, fits } from '@/find'
import { covers, modelsByName } from '@/stores/config'

type Node = {
  key: string // the pattern a tick stores
  label: string
  count?: number
  isCombo?: boolean
  disabled: boolean // inside a ticked folder: ticked with it
  children?: Node[]
  handler?: () => void // what a click on its name does
}

// The patterns a key may use; none allows every model.
const patterns = defineModel<string[]>({ required: true })

const choices = [
  { label: 'All models', value: 'all' },
  { label: 'Only these', value: 'only' },
  { label: 'All but these', value: 'but' },
]

const isDenial = (p: string) => p.startsWith('!')
const access = ref(!patterns.value.length ? 'all' : patterns.value.every(isDenial) ? 'but' : 'only')

// Each choice keeps its own patterns, to be there when one comes back to it.
const left: Record<string, string[]> = {}
watch(access, (now, was) => {
  left[was] = patterns.value
  patterns.value = left[now] ?? []
})

// The same without the ! that each has where they are what is denied.
const named = computed({
  get: () => patterns.value.map(p => (access.value === 'but' ? p.replace(/^!/, '') : p)),
  set: list => {
    const each = new Set(list.flatMap(p => p.split(/[,;\s"'`]+/)).filter(Boolean)) // of a list pasted
    patterns.value = [...each].map(p => (access.value === 'but' ? `!${p.replace(/^!/, '')}` : p))
  },
})

// Those that are for no model there is: mistyped, or for one that is gone or still to come.
const idle = computed(() =>
  named.value.filter(p => !modelsByName.value.some(m => covers(p.replace(/^!/, ''), m.id)))
)

// What was typed counts without Enter too: the field drops it when it is left.
function enter(e: Event) {
  const typed = (e.target as HTMLInputElement).value?.trim()
  if (typed && !named.value.includes(typed)) named.value = [...named.value, typed]
}

const find = ref('')

// Esc clears a search before it closes the dialog.
function clearFind(e: KeyboardEvent) {
  if (!find.value) return

  e.stopPropagation()
  find.value = ''
}

// The folders with a tick inside are open to begin with, or it would not be seen.
const expanded = ref([...new Set(named.value.flatMap(foldersOf))])

const nodes = computed(() => nodesIn('', false))
const all = computed(() => flat(nodes.value))
const folders = computed(() => all.value.filter(n => n.children).map(n => n.key))
const ticked = computed(() => all.value.filter(isTicked).map(n => n.key))

// a/b/c is in a/* and a/b/*
function foldersOf(pattern: string) {
  const names = pattern.replace(/\/\*$/, '').split('/')
  return names.slice(1).map((_, i) => `${names.slice(0, i + 1).join('/')}/*`)
}

function nodesIn(prefix: string, isCovered: boolean): Node[] {
  const inside = modelsByName.value.filter(m => m.id.startsWith(prefix))
  const tails = inside.map(m => m.id.slice(prefix.length))
  const folders = new Set(tails.filter(t => t.includes('/')).map(t => t.split('/')[0]!))

  const branches = [...folders].map(name => {
    const key = `${prefix}${name}/*`
    const within = isCovered || named.value.includes(key)

    return {
      key,
      label: name,
      count: tails.filter(t => t.startsWith(`${name}/`)).length,
      disabled: isCovered,
      children: nodesIn(`${prefix}${name}/`, within),
    }
  })

  const leaves = inside.filter(m => !m.id.slice(prefix.length).includes('/'))

  return [
    ...branches,
    ...leaves.map(m => ({
      key: m.id,
      label: m.id.slice(prefix.length),
      isCombo: m.targets.some(t => t.use),
      disabled: isCovered,
      handler: () => toggle(m.id),
    })),
  ]
}

function flat(list: Node[]): Node[] {
  return list.flatMap(n => [n, ...flat(n.children ?? [])])
}

function isTicked(n: Node) {
  return n.disabled || named.value.includes(n.key)
}

function isFound(n: Node, typed: string) {
  return fits(n.key, typed)
}

// Enter ticks the first found and makes way for the next search.
function tickFirst() {
  const some = all.value.filter(n => isFound(n, find.value)),
    [first] = exactFirst(some, n => n.key, find.value)
  if (!find.value || !first) return

  if (!isTicked(first)) tick([...ticked.value, first.key])
  find.value = ''
}

function toggle(id: string) {
  const isOn = ticked.value.includes(id)
  tick(isOn ? ticked.value.filter(k => k !== id) : [...ticked.value, id])
}

// Ticks say which of the tree's own patterns are stored; whatever else was typed stays.
function tick(keys: string[]) {
  const own = new Set(all.value.map(n => n.key))
  const typed = named.value.filter(p => !own.has(p))

  const free = all.value.filter(n => !n.disabled && keys.includes(n.key)).map(n => n.key)
  const folders = free.filter(k => k.endsWith('/*')).map(k => k.slice(0, -1))
  const isInside = (k: string) => folders.some(f => k.startsWith(f) && k !== `${f}*`)

  named.value = [...typed, ...free.filter(k => !isInside(k))]
}
</script>

<style lang="sass" scoped>
.idle
  color: var(--cooling)

.access
  padding: 6px 8px
  max-height: 280px
  overflow: auto

  :deep(.q-tree__node-header)
    cursor: pointer

  .count
    margin-left: 8px

  .chip
    margin-left: 8px
</style>
