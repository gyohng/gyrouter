<template lang="pug">
q-menu(ref="menu" @show="field?.focus()" @hide="find = ''")
  q-input.find(
    ref="field"
    v-model="find"
    :placeholder="placeholder"
    outlined
    dense
    @keydown.enter="found[0] && pick(found[0])"
    @keydown.down.prevent="enter"
  )
  q-list(ref="list" v-walk dense @keydown="resume")
    template(v-for="(c, i) in found" :key="c.name + c.kind")
      q-item-label(v-if="c.kind && c.kind !== found[i - 1]?.kind" header) {{ c.kind }}
      q-item(clickable @click="pick(c)")
        span.state
          i.st(:class="c.state")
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
export type Choice = { name: string; state: string; kind?: string; note?: string }

// A menu to pick from by typing or by the arrows, to be put in the button that opens it.
const props = defineProps<{ choices: T[]; placeholder: string }>()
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

function enter() {
  const first = list.value?.$el.querySelector('.q-item')
  first?.focus()
}

// Typing goes on in the search, from wherever the arrows have led.
function resume(e: KeyboardEvent) {
  if (e.key.length === 1 && !e.metaKey && !e.ctrlKey) field.value?.focus()
}
</script>
