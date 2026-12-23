<template lang="pug">
q-menu(ref="menu" @show="field ? field.focus() : enter()" @hide="find = ''")
  q-input.find(
    v-if="placeholder"
    ref="field"
    v-model="find"
    :placeholder="placeholder"
    outlined
    dense
    @keydown.enter.prevent="pickFirst"
    @keydown.down.prevent="enter"
  )
  q-list(ref="list" v-walk dense @keydown="resume")
    template(v-for="(c, i) in found" :key="c.name + c.kind")
      q-item-label(v-if="c.kind && c.kind !== found[i - 1]?.kind" header) {{ c.kind }}
      q-item(clickable :active="c.isOn" @click="pick(c)")
        span.state
          i.st(v-if="c.state" :class="c.state")
          | {{ c.name }}
        q-item-section.push(v-if="c.note" side)
          span.hint {{ c.note }}
  .empty(v-if="!found.length") Nothing by that name.
</template>

<script setup lang="ts" generic="T extends Choice">
import { computed, ref, useTemplateRef } from 'vue'
import type { QInput, QList, QMenu } from 'quasar'
import { fits } from '@/find'
import { vWalk } from '@/walk'

// kind heads those of one kind, which stand together; note is said beside the name.
export type Choice = {
  name: string
  state?: string
  kind?: string
  note?: string
  isOn?: boolean
}

// A menu to pick from by the arrows or, with a placeholder to ask for it, by typing, to be put in
// the button that opens it.
const props = defineProps<{ choices: T[]; placeholder?: string }>()
const emit = defineEmits<{ pick: [choice: T] }>()

const find = ref('')

const menu = useTemplateRef<QMenu>('menu'),
  field = useTemplateRef<QInput>('field'),
  list = useTemplateRef<QList>('list')

const found = computed(() => props.choices.filter(c => fits(c.name, find.value)))

function pick(choice: T) {
  menu.value?.hide()
  emit('pick', choice)
}

function pickFirst() {
  if (!found.value[0]) return

  swallow()
  pick(found.value[0])
}

// The button has the focus back before Enter is let go, and that would open the menu again.
function swallow() {
  window.addEventListener('keyup', e => e.stopPropagation(), { once: true, capture: true })
}

function enter() {
  const first = list.value?.$el.querySelector('.q-item')
  first?.focus()
}

// Typing goes on in the search, from wherever the arrows have led.
function resume(e: KeyboardEvent) {
  if (e.key === 'Enter') swallow()
  if (e.key.length === 1 && !e.metaKey && !e.ctrlKey) field.value?.focus()
}
</script>
