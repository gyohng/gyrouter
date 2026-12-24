import { expect, test } from 'bun:test'
import { reactive } from 'vue'
import { clone } from '@/stores/config'

test('a form is cloned whatever of itself got into it', () => {
  const form = reactive({ targets: [{ model: 'a' }, { model: '' }] })
  form.targets = form.targets.filter(t => t.model)
  expect(clone(form)).toEqual({ targets: [{ model: 'a' }] })
})
