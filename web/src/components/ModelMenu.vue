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
    q-item(v-for="m in found" :key="m.id" clickable @click="pick(m.id)")
      span.state
        i.st(:class="modelHealth(m).state")
        | {{ m.id }}
  .empty(v-if="!found.length") Nothing by that name.
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { QInput, QMenu } from 'quasar'
import type { Model } from '@/stores/config'
import { modelHealth } from '@/stores/state'

// A menu of models to pick one from, to be put in the button that opens it.
const props = defineProps<{ models: Model[] }>()
const emit = defineEmits<{ pick: [id: string] }>()

const find = ref(''),
  field = ref<QInput>(),
  menu = ref<QMenu>()

const found = computed(() => {
  const q = find.value.toLowerCase()
  return props.models.filter(m => m.id.toLowerCase().includes(q))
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
