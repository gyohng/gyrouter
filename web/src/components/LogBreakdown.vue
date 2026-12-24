<template lang="pug">
header.head
  h3 Breakdown
  span.dim {{ span ? spanName(span) : `the last ${log.window}` }} · nothing selected

template(v-for="p in parts" :key="p.title")
  .share.cap
    h2 {{ p.title }}
    span.r {{ p.isBad ? 'Errors' : 'Requests' }}
    span.r {{ p.last }}
  .share.pick(v-for="r in p.rows" :key="r.id" @click="narrow(p.filter, r.id)")
    ModelName(v-if="p.filter === 'model'" :id="r.id")
    span.ellipsis(v-else) {{ p.filter === 'key' ? keyName(r.id) : reason(r.id) }}
    span.r {{ whole(r.requests) }}
    span.r {{ r.last }}
    .meter(:class="{ full: p.isBad }")
      i(:style="{ width: r.width }")

.empty(v-if="!parts.length && !log.isSumming && !log.failure")
  | {{ isOfErrors ? 'Nothing failed.' : 'Nothing to break down.' }}
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import ModelName from '@/components/ModelName.vue'
import { dollars, share, whole } from '@/format'
import { split, type Sum } from '@/stores/analytics'
import { keyName } from '@/stores/config'
import { fixed, log, sums } from '@/stores/log'
import { reason } from '@/stores/state'
import { spanName } from '@/timeline'

const route = useRoute(),
  router = useRouter()

const span = computed(fixed)

// A step, so that Back returns from it.
function narrow(filter: 'model' | 'key' | 'error', id: string) {
  void router.push({ query: { ...route.query, window: log.window, [filter]: id } })
}

// What the window's traffic was made of, while no request is open; or its failures, where
// only those are listed.
const isOfErrors = computed(() => log.outcome === 'failed' || !!log.error)

const failed = computed(() => {
  const isShown = (e?: string) => (log.error ? e === log.error : e && e !== 'cancelled')
  return sums.value.filter(s => isShown(s.group[2]))
})

function rows(of: Sum[], last: (s: Sum, all: number) => string) {
  const all = of.reduce((n, s) => n + s.requests, 0)

  return of.slice(0, 10).map(s => ({
    id: s.group[0]!,
    requests: s.requests,
    last: last(s, all),
    width: `${(s.requests / of[0]!.requests) * 100}%`,
  }))
}

const parts = computed(() => {
  const isBad = isOfErrors.value,
    list = isBad ? failed.value : sums.value

  const ofAll = (s: Sum, n: number) => share(s.requests, n)
  const [last, say] = isBad ? ['Share', ofAll] : ['Cost $', (s: Sum) => dollars(s.cost, 2)]

  const models = rows(
      split(list, s => s.group[1]!),
      say
    ),
    keys = rows(
      split(list, s => s.group[0]!),
      say
    ),
    errors = rows(
      split(failed.value, s => s.group[2]!),
      ofAll
    )

  const traffic = [
    { title: 'By model', last, isBad, filter: 'model' as const, rows: models },
    { title: 'By key', last, isBad, filter: 'key' as const, rows: keys },
  ]
  const wrong = [
    { title: 'By error', last: 'Share', isBad: true, filter: 'error' as const, rows: errors },
  ]

  return (isBad ? [...wrong, ...traffic] : [...traffic, ...wrong]).filter(p => p.rows.length)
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
