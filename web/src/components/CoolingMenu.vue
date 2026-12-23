<template lang="pug">
a.cooling(
  v-if="state.cooling.length"
  role="button"
  tabindex="0"
  @click="isOpen = !isOpen"
  @keydown.enter.self="isOpen = true"
)
  i.st(:class="worst")
  | {{ troubled }}
  //- beside the narrow rail, or over the drawer, which leaves no room beside it
  //- by itself it would open again on letting go of the Enter that followed a link in it
  q-menu(
    v-model="isOpen"
    no-parent-event
    :anchor="hasDrawer ? 'top left' : 'top right'"
    self="bottom left"
    :offset="[hasDrawer ? 0 : 8, 0]"
  )
    .menu
      header
        h3.grow {{ troubled }}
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
          .hint(v-if="c.class === 'quota'") {{ spentOf(c.key.split('/')[0]) }}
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
import { computed, ref, watch } from 'vue'
import SaidText from '@/components/SaidText.vue'
import { canAsk, isTryingAll, retrying, tryAgain } from '@/retry'
import { spentOf } from '@/stores/quota'
import { hasDrawer } from '@/stores/session'
import { cooled, cooledName, failures, remedy, state, troubled } from '@/stores/state'

const isOpen = ref(false)

// What does not answer, from any page, each a click from being tried again.
const worst = computed(() => (failures.value ? 'failed' : 'cooling'))
const waiting = computed(() => state.cooling.filter(c => !remedy(c)).map(c => c.key))

// Gone with the last of them, it would open by itself with the next.
watch(
  () => state.cooling.length,
  n => {
    if (!n) isOpen.value = false
  }
)
</script>

<style lang="sass" scoped>
.menu
  width: min(420px, 100vw - 16px)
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
