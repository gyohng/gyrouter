<template lang="pug">
span.model
  span(v-if="cut" :class="{ long: cut > 3 }") {{ id.slice(0, cut) }}
  b {{ id.slice(cut) }}
</template>

<script setup lang="ts">
import { computed } from 'vue'

// A model's id with its folder muted.
const props = defineProps<{ id: string }>()

const cut = computed(() => props.id.lastIndexOf('/') + 1)
</script>
