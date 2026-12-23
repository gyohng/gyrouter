<template lang="pug">
q-menu(ref="menu" style="min-width: 260px" @show="field?.focus()" @hide="find = ''")
  q-input.find(
    ref="field"
    v-model="find"
    placeholder="Find a credential or a model"
    outlined
    dense
    @keydown.enter="found[0] && pick(found[0])"
  )
  q-list(dense)
    template(v-for="(c, i) in found" :key="c.key")
      q-item-label(v-if="c.kind !== found[i - 1]?.kind" header) {{ c.kind }}
      q-item(clickable @click="pick(c)")
        span.state
          i.st(:class="c.health.state")
          | {{ c.name }}
  .empty(v-if="!found.length") Nothing by that name.
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { QInput, QMenu } from 'quasar'
import { fits } from '@/find'
import { credentialsByName, modelsByName, type Target } from '@/stores/config'
import { credentialHealth, modelHealth } from '@/stores/state'

// What a model can be given as a target: a credential, or a model other than itself.
const props = defineProps<{ self: string }>()
const emit = defineEmits<{ pick: [target: Partial<Target>] }>()

const find = ref(''),
  field = ref<QInput>(),
  menu = ref<QMenu>()

const choices = computed(() => [
  ...credentialsByName.value.map(c => ({
    key: `credential ${c.id}`,
    kind: 'Credentials',
    name: c.name,
    health: credentialHealth(c.id),
    target: { credential: c.id, model: '' },
  })),
  ...modelsByName.value
    .filter(m => m.id !== props.self)
    .map(m => ({
      key: `model ${m.id}`,
      kind: 'Models',
      name: m.id,
      health: modelHealth(m),
      target: { use: m.id },
    })),
])

const found = computed(() => choices.value.filter(c => fits(c.name, find.value)))

function pick(choice: { target: Partial<Target> }) {
  menu.value?.hide()
  emit('pick', choice.target)
}
</script>
