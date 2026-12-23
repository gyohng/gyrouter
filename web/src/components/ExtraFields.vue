<template lang="pug">
.stack.extra
  q-tabs(v-model="kind" align="left" :breakpoint="0" dense)
    q-tab(v-for="k in kinds" :key="k" :name="k")
      | {{ k }}
      span.count(v-if="extra[k]") {{ Object.keys(extra[k]).length }}

  //- one editor per kind, so that each keeps what was typed into it
  JsonField(
    v-for="k in kinds"
    v-show="k === kind"
    :key="k"
    :model-value="extra[k]"
    @update:model-value="set(k, $event)"
  )
</template>

<script setup lang="ts">
import { ref } from 'vue'
import JsonField from '@/components/JsonField.vue'

type Extra = Record<string, Record<string, unknown>>

// JSON merged into the outgoing body, kept apart by the kind of request it goes into.
const props = defineProps<{ kinds: string[] }>()
const extra = defineModel<Extra>({ required: true })

const kind = ref(props.kinds.find(k => extra.value[k]) ?? props.kinds[0])

function set(k: string, v?: Record<string, unknown>) {
  if (v) extra.value[k] = v
  else delete extra.value[k]
}
</script>

<style lang="sass" scoped>
.extra
  grid-template-columns: minmax(0, 1fr) // the tabs scroll where they do not fit
  gap: 8px
</style>
