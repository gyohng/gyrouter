<template lang="pug">
//- no-refocus: the form it opens takes the focus, not the button that opened this
q-dialog(:model-value="true" :maximized="Screen.width <= 760" no-refocus @hide="emit('done')")
  .dialog.wide
    header
      h1 New credential
      q-btn.icon.push(v-close-popup flat :icon="symOutlinedClose" aria-label="Close")

    .body
      q-input(
        v-model="find"
        placeholder="Find a preset"
        outlined
        dense
        autofocus
        @keydown.enter.prevent="pickFirst"
      )
        template(#prepend)
          q-icon(:name="symOutlinedSearch")

      .field.loose(v-for="g in shown" :key="g.title")
        h2 {{ g.title }}
        .presets
          button.preset(
            v-for="p in g.presets"
            :key="p.name"
            type="button"
            @click="emit('pick', fresh(p))"
          )
            b {{ p.name }}
            span {{ p.says }}

    footer
      span.hint.grow A preset only fills the form. Everything it fills stays editable.
      q-btn(v-close-popup label="Cancel")
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { Screen } from 'quasar'
import { symOutlinedClose, symOutlinedSearch } from '@quasar/extras/material-symbols-outlined'
import { fresh, groups } from '@/presets'
import type { Credential } from '@/stores/config'

const emit = defineEmits<{ pick: [Credential]; done: [] }>()

const find = ref('')

const shown = computed(() => {
  const q = find.value.toLowerCase()
  const some = groups.map(g => ({
    title: g.title,
    presets: g.presets.filter(p => p.name.toLowerCase().includes(q)),
  }))

  return some.filter(g => g.presets.length)
})

// Enter takes the first that is left: "deep", Enter, and the form is open.
function pickFirst() {
  const p = shown.value[0]?.presets[0]
  if (p) emit('pick', fresh(p))
}
</script>

<style lang="sass" scoped>
.presets
  display: grid
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr))
  gap: 8px

.preset
  display: grid
  gap: 2px
  padding: 8px 10px
  border: 1px solid var(--line)
  border-radius: var(--radius)
  background: var(--white)
  text-align: left
  cursor: pointer

  &:hover
    border-color: var(--ink-4)

  span
    font-size: 12px
    line-height: 16px
    color: var(--ink-3)
</style>
