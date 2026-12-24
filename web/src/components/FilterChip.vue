<template lang="pug">
button.chip.big(type="button" :class="model ? 'on' : 'off'")
  span.ellipsis(:title="model ? chosen : undefined") {{ model ? chosen : label }}
  q-icon(:name="symOutlinedKeyboardArrowDown" size="14px")
  FindMenu(
    :choices="choices"
    :placeholder="choices.length > FEW ? 'Find' : undefined"
    @pick="model = $event.value"
  )
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { symOutlinedKeyboardArrowDown } from '@quasar/extras/material-symbols-outlined'
import FindMenu from '@/components/FindMenu.vue'

// A filter that is one of a list, or nothing: the chip names what it narrows to.
// nameOf tells the name of one that is no longer on the list. Of those seen in what is filtered,
// they are offered too, after the others.
const props = defineProps<{
  label: string
  options: { value: string; label: string }[]
  nameOf?: (value: string) => string
  seen?: string[]
}>()
const model = defineModel<string>({ required: true })

const FEW = 12 // read faster than searched

const choices = computed(() => {
  const listed = new Set(props.options.map(o => o.value))
  const gone = [...new Set(props.seen)].filter(id => id && !listed.has(id))

  const all = [
    { value: '', name: 'Any' },
    ...props.options.map(o => ({ value: o.value, name: o.label })),
    ...gone.map(id => ({ value: id, name: said(id), kind: 'No longer here' })),
  ]

  return all.map(c => ({ ...c, isOn: !!c.value && c.value === model.value }))
})

function said(id: string) {
  return props.nameOf?.(id) ?? id
}

const chosen = computed(() => {
  const listed = props.options.find(o => o.value === model.value)
  return listed?.label ?? said(model.value)
})
</script>

<style lang="sass" scoped>
.chip
  max-width: 100%
</style>
