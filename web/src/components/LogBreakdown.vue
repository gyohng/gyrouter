<template lang="pug">
header.head
  h3 Breakdown
  span.dim the last {{ log.window }} · nothing selected

template(v-for="p in parts" :key="p.title")
  .share.cap
    h2 {{ p.title }}
    span.r Requests
    span.r {{ p.last }}
  .share.pick(v-for="r in p.rows" :key="r.id" @click="log[p.filter] = r.id")
    ModelName(v-if="p.filter === 'model'" :id="r.id")
    span.ellipsis(v-else) {{ p.filter === 'key' ? keyName(r.id) : reason(r.id) }}
    span.r {{ whole(r.requests) }}
    span.r {{ r.last }}
    .meter(:class="{ full: p.filter === 'error' }")
      i(:style="{ width: r.width }")

.empty(v-if="!sums.length && !log.isReading && !log.failure") Nothing has come through in this window.
</template>

<script setup lang="ts">
import { computed } from 'vue'
import ModelName from '@/components/ModelName.vue'
import { dollars, share, whole } from '@/format'
import { split, type Sum } from '@/stores/analytics'
import { keyName } from '@/stores/config'
import { log, sums } from '@/stores/log'
import { reason } from '@/stores/state'

// What the window's traffic was made of, while no request is open.
const failed = computed(() => sums.value.filter(s => s.group[2] && s.group[2] !== 'cancelled'))

function rows(of: Sum[], last: (s: Sum, all: number) => string) {
  const all = of.reduce((n, s) => n + s.requests, 0)

  return of.slice(0, 10).map(s => ({
    id: s.group[0]!,
    requests: s.requests,
    last: last(s, all),
    width: share(s.requests, of[0]!.requests),
  }))
}

const parts = computed(() => {
  const cost = (s: Sum) => dollars(s.cost, 2)

  const models = split(sums.value, s => s.group[1]!),
    keys = split(sums.value, s => s.group[0]!),
    errors = split(failed.value, s => s.group[2]!)

  const all = [
    { title: 'By model', last: 'Cost $', filter: 'model' as const, rows: rows(models, cost) },
    { title: 'By key', last: 'Cost $', filter: 'key' as const, rows: rows(keys, cost) },
    {
      title: 'By error',
      last: 'Share',
      filter: 'error' as const,
      rows: rows(errors, (s, n) => share(s.requests, n)),
    },
  ]

  return all.filter(p => p.rows.length)
})
</script>

<style lang="sass" scoped>
.share
  display: grid
  grid-template-columns: minmax(0, 1fr) 56px 64px
  align-items: center
  gap: 2px 12px
  padding: 7px 20px

  &.pick
    cursor: pointer

    &:hover
      background: var(--ground)

  .r
    text-align: right

  &.cap
    padding-top: 16px

    .r
      font: 500 11px/16px var(--sans)
      color: var(--ink-3)
</style>
