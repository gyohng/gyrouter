<template lang="pug">
button.chip.big(type="button" :class="chosen ? 'on' : 'off'")
  | {{ chosen?.label ?? label }}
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
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { symOutlinedKeyboardArrowDown } from '@quasar/extras/material-symbols-outlined'

// A filter that is one of a list, or nothing: the chip names what it narrows to.
const props = defineProps<{ label: string; options: { value: string; label: string }[] }>()
const model = defineModel<string>({ required: true })

const chosen = computed(() => props.options.find(o => o.value === model.value))
</script>
