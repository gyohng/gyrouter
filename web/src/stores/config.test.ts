import { expect, test } from 'bun:test'
import { reactive } from 'vue'
import { clone, filed } from '@/stores/config'

test('a form is cloned whatever of itself got into it', () => {
  const form = reactive({ targets: [{ model: 'a' }, { model: '' }] })
  form.targets = form.targets.filter(t => t.model)
  expect(clone(form)).toEqual({ targets: [{ model: 'a' }] })
})

test.each([
  ['vllm', './models/qwen.gguf', 'vllm/models/qwen.gguf'],
  ['vllm', '../qwen (1)', 'vllm/qwen-(1)'],
  ['', 'C:\\models\\q.gguf', 'C:-models-q.gguf'],
  ['glm/', '', 'glm'],
])('in the folder %p, %p is filed as %p', (folder, upstream, id) => {
  expect(filed(folder, upstream)).toBe(id)
})
