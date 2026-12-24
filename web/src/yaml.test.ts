import { expect, test } from 'bun:test'
import { isRaw, read, written } from '@/yaml'

const body = { system: 'One.\nTwo.', n: 0, off: 'no', at: '2026-12-22', id: '007', none: null }

test('what is written, as YAML or as JSON, reads the same', () => {
  expect(written(body)).toContain('system: |-\n  One.\n  Two.')
  expect(read(written(body))).toEqual(body)

  isRaw.value = true
  expect(JSON.parse(written(body))).toEqual(body)
  isRaw.value = false
})

test('a part of an object is read as one', () => {
  expect(read('"a": 1,\n"b": [2],\n')).toEqual({ a: 1, b: [2] })
  expect(read('"a"')).toBe('a')
})

test('JSON indented with tabs is read, and what is neither is refused', () => {
  expect(read('{\n\t"a": {\n\t\t"b": 1\n\t}\n}')).toEqual({ a: { b: 1 } })
  expect(() => read('{"a": 1')).toThrow()
})
