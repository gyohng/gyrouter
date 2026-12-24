<template lang="pug">
section.sec(v-if="barred.length")
  header
    h2 Not for
    span.hint These keys may not use it. Click one to let it.
  .chips
    button.chip.big(v-for="k in barred" :key="k.id" type="button" @click="open(k)") {{ k.name }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { allow } from '@/allow'
import { allowing, allows, clone, keysByName, type Key } from '@/stores/config'

// The keys that a model is kept from.
const props = defineProps<{ id: string }>()

const router = useRouter()

const barred = computed(() => keysByName.value.filter(k => k.enabled && !allows(k, props.id)))

// Where a pattern for more than this model is in the way, that is for the key's own dialog.
function open(k: Key) {
  if (allowing(k, props.id)) void allow(clone(k), props.id)
  else void router.push({ path: '/', query: { key: k.id } })
}
</script>
