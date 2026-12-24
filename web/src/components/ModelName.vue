<template lang="pug">
span.model
  span(v-if="cut" :class="{ long: cut > 3 }") {{ id.slice(0, cut) }}
  wbr(v-if="cut")
  b(ref="name") {{ id.slice(cut) }}
  i(v-if="isCut" ref="end" :data-end="id.slice(-3)" aria-hidden="true")
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, useTemplateRef, watch } from 'vue'

// A model's id with its folder muted. Long names often differ only at the end, so one that is cut
// has its end drawn after the dots. The text itself stays whole, to be found and copied.
const props = defineProps<{ id: string }>()

const name = useTemplateRef('name'),
  end = useTemplateRef('end'),
  isCut = ref(false)

const cut = computed(() => props.id.lastIndexOf('/') + 1)

const width = (e: Element | null) => e?.getBoundingClientRect().width ?? 0

function measure() {
  const room = width(name.value) + width(end.value)
  isCut.value = name.value!.scrollWidth > room + 0.5
}

const observer = new ResizeObserver(measure)

watch(() => props.id, measure, { flush: 'post' })

onMounted(() => observer.observe(name.value!))
onUnmounted(() => observer.disconnect())
</script>
