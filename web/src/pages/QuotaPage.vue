<template lang="pug">
q-page.page.narrow
  PageBar(title="Quota")
    q-btn(
      :icon="symOutlinedRefresh"
      label="Read all"
      :loading="isReading"
      @click="readAll(readAgain)"
    )
    q-btn(:icon="symOutlinedAdd" label="Add tracker" @click="editing = blank()")

  .pane
    .tiles
      QuotaTile(
        v-for="(t, i) in config.trackers"
        :key="t.id"
        :tracker="t"
        @edit="editing = t"
        @lift="dragged = i"
        @step="move(i, i + $event)"
        @dragover.prevent
        @drop="move(dragged, i)"
      )
    .empty(v-if="!config.trackers.length")
      span A tracker shows what an account has left: a name, a credential and where to read it.
      q-btn(:icon="symOutlinedAdd" label="Add tracker" @click="editing = blank()")

  TrackerDialog(v-if="editing" :item="editing" @done="editing = undefined")
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { symOutlinedAdd, symOutlinedRefresh } from '@quasar/extras/material-symbols-outlined'
import PageBar from '@/components/PageBar.vue'
import QuotaTile from '@/components/QuotaTile.vue'
import TrackerDialog from '@/components/TrackerDialog.vue'
import { attempt } from '@/attempt'
import { config, reorder, type Tracker } from '@/stores/config'
import { readAgain, readQuota } from '@/stores/quota'

const editing = ref<Tracker>(),
  isReading = ref(false),
  dragged = ref(-1)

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
  grid-template-columns: repeat(auto-fill, minmax(min(360px, 100%), 1fr))
  gap: 16px
  padding: 20px
</style>
