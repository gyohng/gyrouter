<template lang="pug">
q-page.page.narrow
  PageBar(title="Quota")
    span.dim.ellipsis.gt-xs Read when this page opens. Routing never waits on it.
    q-btn(:icon="symOutlinedRefresh" label="Read all" :loading="isReading" @click="readAll")
    q-btn(:icon="symOutlinedAdd" label="Add tracker" @click="editing = blank()")

  .pane
    .tiles
      QuotaTile(v-for="t in config.trackers" :key="t.id" :tracker="t" @edit="editing = t")
      button.box.tile.add(type="button" @click="editing = blank()")
        q-icon(:name="symOutlinedAdd" size="20px")
        b Add tracker
        span.hint A name, a credential and a kind.

  TrackerDialog(v-if="editing" :item="editing" @done="editing = undefined")
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { symOutlinedAdd, symOutlinedRefresh } from '@quasar/extras/material-symbols-outlined'
import PageBar from '@/components/PageBar.vue'
import QuotaTile from '@/components/QuotaTile.vue'
import TrackerDialog from '@/components/TrackerDialog.vue'
import { attempt } from '@/attempt'
import { config, type Tracker } from '@/stores/config'
import { loadQuota, readAgain } from '@/stores/quota'

const editing = ref<Tracker>(),
  isReading = ref(false)

function blank(): Tracker {
  return { id: '', name: '', credential: config.credentials[0]?.id ?? '', kind: 'headers' }
}

async function readAll() {
  isReading.value = true
  await attempt(() => Promise.all(config.trackers.map(t => readAgain(t.id))))
  isReading.value = false
}

void attempt(loadQuota)
</script>

<style lang="sass" scoped>
.tiles
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(min(360px, 100%), 1fr))
  align-items: start
  gap: 16px
  padding: 20px

.add
  place-content: center
  justify-items: center
  gap: 4px
  min-height: 132px
  border-style: dashed
  background: none
  color: var(--ink-2)
  cursor: pointer
</style>
