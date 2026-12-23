<template lang="pug">
section.sec(v-for="t in trackers" :key="t.id")
  header
    h2 Quota
    span.hint {{ readWhen(t) }}
    q-btn.icon.small.push(
      v-if="!PASSING.includes(t.kind)"
      flat
      :icon="symOutlinedRefresh"
      :loading="quota.reading[t.id]"
      aria-label="Read its quota again"
      @click="attempt(() => readAgain(t.id))"
    )
  QuotaReading(:tracker="t")

section.sec(v-if="!trackers.length && isReadable")
  header
    h2 Quota
    span.hint
      | What the account has left.
      template(v-if="UNOFFICIAL.includes(kindFor(credential))")
        |
        | This asks an endpoint that its vendor does not document.
    q-btn.small.push(label="Track it" :loading="isStarting" @click="start")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { symOutlinedRefresh } from '@quasar/extras/material-symbols-outlined'
import QuotaReading from '@/components/QuotaReading.vue'
import { attempt } from '@/attempt'
import { config, type Credential } from '@/stores/config'
import { kindFor, PASSING, quota, readAgain, readQuota, readWhen } from '@/stores/quota'
import { track, UNOFFICIAL, untracked } from '@/stores/quota'

// What a credential's account has left, beside its settings.
const props = defineProps<{ credential: Credential }>()

const isStarting = ref(false)

const trackers = computed(() => config.trackers.filter(t => t.credential === props.credential.id))
const isReadable = computed(() => untracked().some(c => c.id === props.credential.id))

for (const t of trackers.value) void attempt(() => readQuota(t.id))

async function start() {
  isStarting.value = true
  await attempt(async () => readAgain(await track(props.credential)))
  isStarting.value = false
}
</script>
