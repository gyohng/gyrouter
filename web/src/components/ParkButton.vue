<template lang="pug">
q-btn.icon.small(
  flat
  :icon="symOutlinedPause"
  :title="`Park ${name}: keep it, and have no model ask it`"
  :aria-label="`Park ${name}`"
  @click="park(credentialOf(id)!)"
)
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { symOutlinedPause } from '@quasar/extras/material-symbols-outlined'
import { park } from '@/park'
import { credentialName, credentialOf } from '@/stores/config'

// Takes an account that fails out of use, where it is seen to fail.
const props = defineProps<{ id: string }>()
const name = computed(() => credentialName(props.id))
</script>
