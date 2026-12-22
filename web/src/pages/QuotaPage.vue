<template lang="pug">
q-page.page
  PageBar(title="Quota")
    q-btn(
      v-if="config.trackers.length"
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

  .pane
    .tiles(v-drag="move" :style="{ '--columns': columns }")
      q-resize-observer(:debounce="0" @resize="width = $event.width")
      QuotaTile(
        v-for="(t, i) in config.trackers"
        :key="t.id"
        :tracker="t"
        :style="{ gridColumn: (i % columns) + 1 }"
        @edit="editing = t"
        @step="move(i, i + $event)"
      )
    .empty(v-if="!config.trackers.length")
      span A tracker shows what an account has left: a name, a credential and where to read it.
      q-btn(
        v-if="config.credentials.length"
        color="dark"
        :icon="symOutlinedAdd"
        label="Add tracker"
        @click="editing = blank()"
      )
      q-btn(v-else color="dark" label="Add a credential" to="/credentials?new")

  TrackerDialog(v-if="editing" :item="editing" @done="editing = undefined")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedAdd, symOutlinedRefresh } from '@quasar/extras/material-symbols-outlined'
import PageBar from '@/components/PageBar.vue'
import QuotaTile from '@/components/QuotaTile.vue'
import TrackerDialog from '@/components/TrackerDialog.vue'
import { attempt } from '@/attempt'
import { vDrag } from '@/drag'
import { config, reorder, type Tracker } from '@/stores/config'
import { readAgain, readQuota } from '@/stores/quota'

const editing = ref<Tracker>(),
  isReading = ref(false),
  width = ref(0)

// Each tile keeps to its column, however tall the others get as they are read.
const columns = computed(() => Math.max(Math.floor((width.value - 24) / 376), 1))

// A new tracker is for the first credential that has none.
function blank(): Tracker {
  const isTracked = (id: string) => config.trackers.some(t => t.credential === id)
  const next = config.credentials.find(c => !isTracked(c.id)) ?? config.credentials[0]

  return { id: '', name: '', credential: next?.id ?? '', kind: '' }
}

// The new order shows at once and is saved behind it.
function move(from: number, to: number) {
  const list = [...config.trackers]
  if (from === to || to < 0 || to >= list.length) return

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
</style>
