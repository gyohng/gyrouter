<template lang="pug">
.stack(v-if="rows")
  .row(v-for="r in rows" :key="r.label")
    span.label {{ r.label }}
    ol
      li(v-for="(w, i) in r.waits" :key="i")
        i.st.failed
        span.wait {{ w }}
      li.end
        i.st.healthy
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { millis, waits } from '@/cooldown'
import type { Policy } from '@/stores/config'

// When a failing target is tried again under a policy: a cross for each try that fails, and
// between them how long it is left alone. The widths are not to scale.
const props = defineProps<{ policy: Policy }>()

const rows = computed(() => {
  const backoff = millis(props.policy.backoff),
    probe = millis(props.policy.probe)
  if (!(backoff >= 0 && probe > 0)) return

  const all = waits(backoff, probe).map(told),
    last = told(probe)
  const some = all.length > 6 ? [...all.slice(0, 3), '…', ...all.slice(-2)] : all

  return [
    { label: 'Errors in a row', waits: [...some, all.at(-1)] },
    { label: 'Out of quota for days', waits: [last, last, last, last] },
  ]
})

// 256000 → "4m16s", as it is typed in the fields
function told(ms: number) {
  if (!ms) return '0s'
  if (ms < 1000) return `${ms}ms`

  const h = Math.floor(ms / 3_600_000),
    m = Math.floor(ms / 60_000) % 60,
    s = (ms / 1000) % 60
  return [h && `${h}h`, m && `${m}m`, s && `${s}s`].filter(Boolean).join('')
}
</script>

<style lang="sass" scoped>
.stack
  gap: 10px

.row
  display: grid
  grid-template-columns: 140px minmax(0, 1fr)
  align-items: center

.label
  font-size: 12px
  color: var(--ink-2)

ol
  display: flex
  flex-wrap: wrap
  margin: 0
  padding: 0
  list-style: none

li
  display: flex
  flex: 1 1 auto
  gap: 3px
  align-items: center

  &.end
    flex: none

.wait
  display: flex
  flex: 1
  gap: 4px
  align-items: center
  margin-right: 3px
  font-size: 11px
  line-height: 16px
  color: var(--ink-3)
  white-space: nowrap

  &:before, &:after
    content: ''
    flex: 1
    height: 1px
    background: var(--line-strong)

@media (max-width: 760px)
  .row
    grid-template-columns: minmax(0, 1fr)
</style>
