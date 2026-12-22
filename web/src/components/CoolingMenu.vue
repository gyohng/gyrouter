<template lang="pug">
a.cooling(v-if="state.cooling.length")
  i.st(:class="worst")
  | {{ failures === state.cooling.length ? `${failures} failed` : `${state.cooling.length} cooling` }}
  q-menu(anchor="top right" self="bottom left" :offset="[8, 0]")
    .menu
      header
        h3 Cooling down
        span.dim Reset lets the next request try it.
      .row(v-for="c in state.cooling" :key="c.key")
        i.st(:class="cooled(c).state")
        .grow
          router-link.ellipsis(v-close-popup :to="`/credentials?id=${c.key.split('/')[0]}`") {{ name(c.key) }}
          .dim {{ cooled(c).text }}
        q-btn.small(label="Reset" @click="attempt(() => reset(c.key))")
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { attempt } from '@/attempt'
import { credentialName } from '@/stores/config'
import { cooled, failures, reset, state } from '@/stores/state'

// What the router is leaving alone, from any page, each a click from being tried again.
const worst = computed(() => (failures.value ? 'failed' : 'cooling'))

// "<credential>/<upstream model>", or a whole credential
function name(key: string) {
  const [credential, ...model] = key.split('/')
  const whose = credentialName(credential!)

  return model.length ? `${whose} → ${model.join('/')}` : `${whose}, every model`
}
</script>

<style lang="sass" scoped>
.menu
  width: 360px
  padding: 12px 14px

  header
    display: grid
    gap: 2px
    margin-bottom: 8px

.row
  display: flex
  align-items: center
  gap: 10px
  padding: 8px 0
  border-top: 1px solid var(--line)

  .dim
    font-size: 12px
</style>
