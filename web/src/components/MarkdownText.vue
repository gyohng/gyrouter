<template lang="pug">
.markdown(v-html="html" @click="copyCode")
</template>

<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { copy } from '@/attempt'
import { rendered } from '@/markdown'

const props = defineProps<{ text: string }>()

const html = ref(rendered(props.text))
let frame = 0

// A fast model writes many times a frame; what it wrote is rendered once.
function render() {
  frame = 0
  html.value = rendered(props.text)
}

watch(
  () => props.text,
  () => (frame ||= requestAnimationFrame(render))
)

onUnmounted(() => cancelAnimationFrame(frame))

function copyCode(e: MouseEvent) {
  const button = (e.target as Element).closest('.fence button')
  const code = button?.closest('.fence')?.querySelector('pre')

  if (code) void copy(code.textContent, 'Code')
}
</script>

<style lang="sass" scoped>
.markdown
  font-size: 14px
  line-height: 22px
  overflow-wrap: anywhere

  :deep()
    > :first-child
      margin-top: 0

    > :last-child
      margin-bottom: 0

    p, ul, ol, blockquote, .fence, .scroll, hr, pre
      margin: 12px 0

    h1, h2, h3, h4, h5, h6
      margin: 20px 0 8px
      font: 600 14px/22px var(--sans)

    h1
      font-size: 18px
      line-height: 26px

    h2
      font-size: 16px
      line-height: 24px

    ul, ol
      padding-left: 24px

    li, li > p, li > ul, li > ol
      margin-block: 4px

    a
      color: var(--accent)

      &:hover
        text-decoration: underline

    blockquote
      margin-inline: 0
      padding-left: 12px
      border-left: 2px solid var(--line-strong)
      color: var(--ink-2)

    hr
      border: 0
      border-top: 1px solid var(--line)

    code
      padding: 1px 4px
      border-radius: 4px
      background: var(--well)
      font: 12.5px/1 var(--mono)

    pre code
      padding: 0
      background: none
      font: inherit

    .fence
      border: 1px solid var(--line)
      border-radius: var(--radius)
      background: var(--white)
      overflow: hidden

      header
        display: flex
        justify-content: space-between
        padding: 4px 12px
        border-bottom: 1px solid var(--line)
        font: 500 12px/20px var(--sans)
        color: var(--ink-3)

      button
        padding: 0
        border: 0
        background: none
        font: inherit
        color: inherit
        cursor: pointer

        &:hover
          color: var(--ink)

      pre
        margin: 0
        background: none
        box-shadow: none

    .scroll
      overflow-x: auto

    table
      border-collapse: collapse
      font-size: 13px
      line-height: 20px

    th, td
      padding: 5px 16px 5px 0
      border-bottom: 1px solid var(--line)
      text-align: left
      vertical-align: top
      overflow-wrap: normal

    th
      font-weight: 600

    .hljs-comment, .hljs-quote, .hljs-meta
      color: var(--ink-3)

    .hljs-keyword, .hljs-built_in, .hljs-type, .hljs-selector-tag, .hljs-section
      color: var(--accent)

    .hljs-string, .hljs-regexp, .hljs-addition
      color: var(--healthy)

    .hljs-number, .hljs-literal, .hljs-attr, .hljs-attribute, .hljs-symbol
      color: var(--cooling)

    .hljs-title, .hljs-name
      color: var(--busy)

    .hljs-deletion
      color: var(--failed)
</style>
