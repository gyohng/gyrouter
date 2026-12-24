<template lang="pug">
dl.kv
  dt Version
  dd {{ state.version }}
  dt Started
  dd {{ started }} · up {{ span(now - state.started) }}
  template(v-if="here")
    dt Built with
    dd {{ here.go }}
    dt Data directory
    dd.path {{ here.dir }}
    dt config.json
    dd {{ bytes(here.config) }}
    dt gyrouter.db
    dd {{ bytes(here.log) }} · {{ count(here.rows, 'row') }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { bytes, count, span } from '@/format'
import { now, state, type Instance } from '@/stores/state'

// The build that is running and what it keeps, once the server has told of it.
defineProps<{ here: Instance | undefined }>()

const started = computed(() => {
  const at = { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' } as const
  return new Date(state.started).toLocaleString('en-GB', at)
})
</script>

<style lang="sass" scoped>
// the end tells one from another
dd.path
  white-space: normal
  overflow-wrap: anywhere
</style>
