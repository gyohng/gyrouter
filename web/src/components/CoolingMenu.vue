<template lang="pug">
a.cooling(
  v-if="cooling.length"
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
        h3.grow {{ tally }}
        q-btn.small(
          v-if="waiting.length > 1"
          label="Try all"
          :loading="isTryingAll"
          @click="tryAgain(waiting)"
        )
      LeftWithout.down(:models="down")
      CoolingRow(v-for="c in cooling" :key="c.key" :c="c")
        router-link.ellipsis(v-close-popup :to="`/credentials?id=${c.key.split('/')[0]}`") {{ cooledName(c.key) }}
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import CoolingRow from '@/components/CoolingRow.vue'
import LeftWithout from '@/components/LeftWithout.vue'
import { isTryingAll, tryAgain } from '@/retry'
import { hasDrawer } from '@/stores/session'
import { cooledName, cooling, down, failures, remedy, tally, troubled } from '@/stores/state'

const isOpen = ref(false)

// What does not answer, from any page, each a click from being tried again.
const worst = computed(() => (failures.value || down.value.length ? 'failed' : 'cooling'))
const waiting = computed(() => cooling.value.filter(c => !remedy(c)).map(c => c.key))

// Gone with the last of them, it would open by itself with the next.
watch(
  () => cooling.value.length,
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

.down
  margin-bottom: 12px
</style>
