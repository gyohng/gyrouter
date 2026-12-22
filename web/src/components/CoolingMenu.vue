<template lang="pug">
a.cooling(v-if="state.cooling.length")
  i.st(:class="worst")
  | {{ failures === state.cooling.length ? `${failures} failed` : `${state.cooling.length} cooling` }}
  q-menu(anchor="top right" self="bottom left" :offset="[8, 0]")
    .menu
      header
        h3.grow Cooling down
        q-btn.small(
          v-if="waiting.length > 1"
          label="Try all"
          :loading="isTryingAll"
          @click="tryAgain(waiting)"
        )
      .row(v-for="c in state.cooling" :key="c.key")
        i.st(:class="cooled(c).state")
        .grow
          router-link.ellipsis(v-close-popup :to="`/credentials?id=${c.key.split('/')[0]}`") {{ cooledName(c.key) }}
          .dim {{ cooled(c).text }}
          .hint.quoted
            SaidText(:text="c.message")
        q-btn.small(v-if="remedy(c)" v-close-popup v-bind="remedy(c)")
        q-btn.small(
          v-else
          :label="canAsk(c.key) ? 'Try now' : 'Reset'"
          :loading="retrying.has(c.key)"
          @click="tryAgain([c.key])"
        )
</template>

<script setup lang="ts">
import { computed } from 'vue'
import SaidText from '@/components/SaidText.vue'
import { canAsk, isTryingAll, retrying, tryAgain } from '@/retry'
import { cooled, cooledName, failures, remedy, state } from '@/stores/state'

// What the router is leaving alone, from any page, each a click from being tried again.
const worst = computed(() => (failures.value ? 'failed' : 'cooling'))
const waiting = computed(() => state.cooling.filter(c => !remedy(c)).map(c => c.key))
</script>

<style lang="sass" scoped>
.menu
  width: 420px
  padding: 12px 14px

  header
    display: flex
    align-items: center
    min-height: 28px
    margin-bottom: 8px

.row
  display: flex
  align-items: center
  gap: 10px
  padding: 8px 0
  border-top: 1px solid var(--line)

  .st
    align-self: flex-start
    margin-top: 5px

  .dim
    font-size: 12px
</style>
