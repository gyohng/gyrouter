<template lang="pug">
button.chip.big(type="button" :class="model ? 'on' : 'off'")
  | {{ model ? chosen : label }}
  q-icon(:name="symOutlinedKeyboardArrowDown" size="14px")
  q-menu(auto-close)
    q-list(dense)
      q-item(clickable @click="model = ''")
        q-item-section.dim Any
      q-item(
        v-for="o in options"
        :key="o.value"
        clickable
        :active="o.value === model"
        @click="model = o.value"
      )
        q-item-section {{ o.label }}
      q-item(v-for="id in gone" :key="id" clickable :active="id === model" @click="model = id")
        q-item-section.dim {{ nameOf?.(id) ?? id }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { symOutlinedKeyboardArrowDown } from '@quasar/extras/material-symbols-outlined'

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

const gone = computed(() => {
  const listed = new Set(props.options.map(o => o.value))
  return [...new Set(props.seen)].filter(id => id && !listed.has(id))
})

const chosen = computed(() => {
  const listed = props.options.find(o => o.value === model.value)
  return listed?.label ?? props.nameOf?.(model.value) ?? model.value
})
</script>
