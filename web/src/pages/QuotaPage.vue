<template lang="pug">
q-page.page
  PageBar(title="Quota")
    q-btn(
      v-if="config.trackers.some(t => !PASSING.includes(t.kind))"
      :icon="symOutlinedRefresh"
      label="Read all"
      :loading="isReading"
      @click="readAll(readAgain)"
    )
    q-btn(
      v-if="config.trackers.length"
      :icon="symOutlinedAdd"
      label="Add tracker"
      @click="editing = blank()"
    )

  .empty(v-if="!config.trackers.length")
    span A tracker shows what an account has left of its quota or balance.
    template(v-if="readable.length")
      span.hint These can be read as they are: {{ offered() }}.
      q-btn(color="dark" :label="readyLabel" :loading="isStarting" @click="startAll")
    q-btn(
      v-if="config.credentials.length"
      :color="readable.length ? undefined : 'dark'"
      :icon="symOutlinedAdd"
      label="Add tracker"
      @click="editing = blank()"
    )
    q-btn(v-else color="dark" label="Add a credential" to="/credentials?new")

  .pane(v-else)
    .tiles(v-drag="move" :style="{ '--columns': columns }")
      q-resize-observer(:debounce="0" @resize="width = $event.width")
      QuotaTile(
        v-for="(t, i) in config.trackers"
        :key="t.id"
        :tracker="t"
        :style="{ '--at': i }"
        @edit="editing = t"
      )

  TrackerDialog(v-if="editing" :item="editing" @done="editing = undefined")
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { symOutlinedAdd, symOutlinedRefresh } from '@quasar/extras/material-symbols-outlined'
import PageBar from '@/components/PageBar.vue'
import QuotaTile from '@/components/QuotaTile.vue'
import TrackerDialog from '@/components/TrackerDialog.vue'
import { attempt } from '@/attempt'
import { vDrag } from '@/drag'
import { useAsked } from '@/selection'
import { follow } from '@/stores/arrivals'
import { config, reorder, type Tracker } from '@/stores/config'
import { offered, PASSING, quota, readAgain, readQuota } from '@/stores/quota'
import { trackAll, untracked } from '@/stores/quota'
import { state } from '@/stores/state'

const editing = ref<Tracker>(),
  isReading = ref(false),
  isStarting = ref(false),
  width = ref(0)

useAsked(() => {
  if (config.credentials.length) editing.value = blank()
})

// Each tile keeps to its column, however tall the others get as they are read.
const columns = computed(() => Math.max(Math.floor((width.value - 24) / 336), 1))

// The accounts whose limits can be read with nothing more to fill in.
const readable = computed(untracked),
  readyLabel = computed(() => {
    const [first, ...others] = readable.value
    return others.length ? `Track all ${others.length + 1}` : `Track ${first!.name}`
  })

async function startAll() {
  isStarting.value = true
  await attempt(trackAll)
  isStarting.value = false
}

// A new tracker is for the first credential that has none, one that states its limits before
// one that may not.
function blank(): Tracker {
  const isTracked = (id: string) => config.trackers.some(t => t.credential === id)
  const all = [...untracked(), ...config.credentials]
  const next = all.find(c => !isTracked(c.id)) ?? all[0]

  return { id: '', name: '', credential: next?.id ?? '', kind: '' }
}

// The new order shows at once and is saved behind it.
function move(from: number, to: number) {
  const list = [...config.trackers]
  list.splice(to, 0, ...list.splice(from, 1))
  config.trackers = list

  const ids = list.map(t => t.id)
  void attempt(() => reorder('trackers', ids))
}

// Each shows as it comes: a slow account holds up no other.
async function readAll(read: typeof readAgain) {
  isReading.value = true
  await attempt(() => Promise.all(config.trackers.map(t => read(t.id))))
  isReading.value = false
}

void readAll(readQuota)

// An account that was just used is asked again, but once a minute and only while looked at.
// What comes with the answers comes by itself.
const due = new Map<string, number>()

function readSoon(id: string) {
  if (due.has(id)) return

  const age = Date.now() - (quota.readings[id]?.at ?? 0)
  const read = () => {
    due.delete(id)
    if (!document.hidden) void readQuota(id).catch(() => {})
  }

  due.set(id, window.setTimeout(read, Math.max(61_000 - age, 2000)))
}

const stop = follow(rows => {
  const used = new Set(rows.map(r => r.credential))
  const isAsked = (t: Tracker) => used.has(t.credential) && !PASSING.includes(t.kind)

  for (const t of config.trackers.filter(isAsked)) readSoon(t.id)
})

// Looked at again, it shows what is left now, whatever was used elsewhere meanwhile.
function wake() {
  if (document.hidden || !state.live) return
  for (const t of config.trackers) void readQuota(t.id).catch(() => {})
}

document.addEventListener('visibilitychange', wake)
watch(() => state.live, wake)

onUnmounted(() => {
  stop()
  document.removeEventListener('visibilitychange', wake)
  for (const timer of due.values()) clearTimeout(timer)
})
</script>

<style lang="sass" scoped>
.tiles
  display: grid
  grid-template-columns: repeat(var(--columns), minmax(0, 1fr))
  // rows of a pixel, of which a tile takes as many as it is tall, and the gap below it
  grid-auto-rows: 1px
  grid-auto-flow: dense
  gap: 0 16px
  padding: 20px 20px 4px

  // across, then down
  > .tile
    order: var(--to, var(--at))
    grid-column: calc(mod(var(--to, var(--at)), var(--columns)) + 1)
</style>
