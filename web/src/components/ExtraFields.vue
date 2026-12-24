<template lang="pug">
.stack.extra(ref="editors")
  q-tabs(:model-value="kind" @update:model-value="turn" align="left" :breakpoint="0" dense)
    q-tab(v-for="k in tabs" :key="k" :name="k")
      | {{ k }}
      span.count(v-if="extra[k]") {{ Object.keys(extra[k]).length }}

  //- one editor per kind, so that each keeps what was typed into it
  JsonField(
    v-for="k in tabs"
    v-show="k === kind"
    :key="k"
    :model-value="extra[k]"
    @update:model-value="set(k, $event)"
  )
</template>

<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import JsonField from '@/components/JsonField.vue'
import { refused } from '@/refused'

type Extra = Record<string, Record<string, unknown>>

// JSON merged into the outgoing body, kept apart by the kind of request it goes into.
const props = defineProps<{ kinds: string[] }>()
const extra = defineModel<Extra>({ required: true })

const kind = ref(props.kinds.find(k => extra.value[k]) ?? props.kinds[0])

// What was written for a kind that is spoken no longer is still there, to be seen and removed.
const tabs = computed(() => [...new Set([...props.kinds, ...Object.keys(extra.value)])])

watch(tabs, now => {
  if (!now.includes(kind.value!)) kind.value = now[0]
})

const editors = useTemplateRef('editors')

function turn(to: string) {
  if (!refused(editors.value!)) kind.value = to
}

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
