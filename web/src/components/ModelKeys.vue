<template lang="pug">
section.sec(v-if="barred.length")
  header
    h2 Not for
    span.hint These keys may not use it. Click one to let it.
  .chips
    button.chip.big(v-for="k in barred" :key="k.id" type="button" @click="open(k)")
      span.ellipsis(:title="k.name") {{ k.name }}

KeyDialog(
  v-if="editing"
  :key="editing.id"
  :item="editing"
  @made="offer($event)"
  @copy="editing = $event"
  @done="editing = undefined"
)
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { allow } from '@/allow'
import KeyDialog from '@/components/KeyDialog.vue'
import { useOffer } from '@/offer'
import { allowing, allows, clone, keysByName, type Key } from '@/stores/config'

// The keys that a model is kept from.
const props = defineProps<{ id: string }>()

const editing = ref<Key>()
const offer = useOffer()

const barred = computed(() => keysByName.value.filter(k => k.enabled && !allows(k, props.id)))

// Where a pattern for more than this model is in the way, that is for the key's own dialog.
function open(k: Key) {
  if (allowing(k, props.id)) void allow(clone(k), props.id)
  else editing.value = k
}
</script>

<style lang="sass" scoped>
.chip
  max-width: 100%
</style>
