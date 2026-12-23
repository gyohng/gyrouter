<template lang="pug">
q-menu(ref="menu" @show="field?.focus()" @hide="find = ''")
  q-input.find(
    ref="field"
    v-model="find"
    placeholder="Find a model"
    outlined
    dense
    @keydown.enter="found[0] && pick(found[0].id)"
  )
  q-list(dense)
    template(v-for="(m, i) in found" :key="m.id")
      q-separator.q-my-xs(v-if="i && !lately.has(m.id) && lately.has(found[i - 1].id)")
      q-item(clickable @click="pick(m.id)")
        span.state
          i.st(:class="modelHealth(m).state")
          | {{ m.id }}
  .empty(v-if="!found.length") Nothing by that name.
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { QInput, QMenu } from 'quasar'
import { fits } from '@/find'
import { chats } from '@/stores/chat'
import type { Model } from '@/stores/config'
import { modelHealth } from '@/stores/state'

// A menu of models to pick one from, to be put in the button that opens it.
const props = defineProps<{ models: Model[] }>()
const emit = defineEmits<{ pick: [id: string] }>()

const find = ref(''),
  field = ref<QInput>(),
  menu = ref<QMenu>()

// Of many, the few the last chats were with come first.
const lately = computed(() => {
  if (props.models.length <= 12) return new Set<string>()

  const known = new Set(props.models.map(m => m.id)),
    used = chats.list.map(c => c.model).filter(id => known.has(id))
  return new Set([...new Set(used)].slice(0, 4))
})

const found = computed(() => {
  const first = [...lately.value].map(id => props.models.find(m => m.id === id)!),
    others = props.models.filter(m => !lately.value.has(m.id))
  return [...first, ...others].filter(m => fits(m.id, find.value))
})

function pick(id: string) {
  menu.value?.hide()
  emit('pick', id)
}
</script>

<style lang="sass" scoped>
.find
  position: sticky
  top: 0
  z-index: 1
  padding: 8px
  background: var(--paper)
</style>
