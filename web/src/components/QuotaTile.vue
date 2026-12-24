<template lang="pug">
article.box.tile(:id="tracker.id" :style="{ gridRow: `span ${height + 16}` }")
  q-resize-observer(:debounce="0" @resize="height = $event.height")
  header.lane
    q-icon.grip(
      :name="symOutlinedDragIndicator"
      tabindex="0"
      role="button"
      aria-hidden="false"
      :aria-label="`Move ${tracker.name}: drag it, or use the arrow keys`"
    )
    h3.ellipsis(:title="tracker.name") {{ tracker.name }}
    span.chip(v-if="reading?.plan") {{ reading.plan }}
    q-btn.icon.small.push(flat :icon="symOutlinedEdit" aria-label="Edit" @click="emit('edit')")
    q-btn.icon.small(
      v-if="!PASSING.includes(tracker.kind)"
      flat
      :icon="symOutlinedRefresh"
      :loading="quota.reading[tracker.id]"
      aria-label="Read again"
      @click="reread"
    )

  p.hint
    router-link.to(:to="{ path: '/credentials', query: { id: tracker.credential } }")
      | {{ credentialName(tracker.credential) }}
    |
    | ·
    |
    span(:title="reading && moment(reading.at)") {{ readWhen(tracker) }}
    template(v-if="UNOFFICIAL.includes(tracker.kind)")
      |
      | ·
      |
      span(title="Read from an endpoint its vendor does not document")
        q-icon(:name="symOutlinedWarning" size="14px")
        |
        | undocumented

  QuotaReading(:tracker="tracker")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  symOutlinedDragIndicator,
  symOutlinedEdit,
  symOutlinedRefresh,
  symOutlinedWarning,
} from '@quasar/extras/material-symbols-outlined'
import QuotaReading from '@/components/QuotaReading.vue'
import { attempt } from '@/attempt'
import { moment } from '@/format'
import { credentialName, type Tracker } from '@/stores/config'
import { PASSING, quota, readAgain, readWhen, UNOFFICIAL } from '@/stores/quota'

// What one tracker last read of its account.
const props = defineProps<{ tracker: Tracker }>()
const emit = defineEmits<{ edit: [] }>()

const height = ref(200)

const reading = computed(() => quota.readings[props.tracker.id])

function reread() {
  void attempt(() => readAgain(props.tracker.id))
}
</script>

<style lang="sass" scoped>
.tile
  position: relative // for what measures it
  align-self: start

.grip
  margin-left: -4px

.hint .q-icon
  vertical-align: -2px
</style>
