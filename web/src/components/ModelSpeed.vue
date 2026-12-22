<template lang="pug">
section.sec
  header
    h2 Speed
    span.hint Output tokens a second, while each answer was being written.
    q-btn-toggle.seg.push(
      v-model="range"
      :options="RANGES"
      unelevated
      toggle-color="white"
      toggle-text-color="dark"
    )
  SpeedPanel(
    v-if="speeds.points.length"
    v-bind="speeds"
    :stretches="stretches(span)"
    :size="span.size"
    title="Target"
    :group="p => `${p.served} ${p.credential} ${p.upstream}`"
    :label="name"
  )
  p.dim(v-else) No answer in the last {{ range }} wrote anything.
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, shallowRef, watch } from 'vue'
import SpeedPanel from '@/components/SpeedPanel.vue'
import { addedSpeeds, fetchSpeeds, type Speeds } from '@/stores/analytics'
import { caughtUp, follow, lapse } from '@/stores/arrivals'
import { credentialName } from '@/stores/config'
import { spanOf, stretches, type Range } from '@/timeline'

const RANGES = ['24h', '7d', '30d'].map(r => ({ label: r, value: r }))

const props = defineProps<{ id: string }>()

const range = ref<Range>('7d'),
  speeds = shallowRef<Speeds>({ each: 1, points: [] })

const span = computed(() => spanOf(range.value))

// A target, and under a combo the model that reached it.
function name(group: string) {
  const [served, credential, ...upstream] = group.split(' ')
  const via = served === props.id ? '' : `${served}: `

  return `${via}${credentialName(credential!)} → ${upstream.join(' ')}`
}

const only = { model: props.id }

let turn = 0

async function load() {
  const asked = ++turn
  const [got, more] = await caughtUp(until => fetchSpeeds(span.value, only, until))
  if (asked === turn) speeds.value = addedSpeeds(got, more, span.value, only)
}

watch([span, lapse], () => void load(), { immediate: true })
onUnmounted(follow(rows => (speeds.value = addedSpeeds(speeds.value, rows, span.value, only))))
</script>
