import { expect, test } from 'bun:test'
import { newCredential } from '@/stores/config'
import { kindFor } from '@/stores/quota'

test.each([
  ['cli', 'agy', 'agy', 'agy'],
  ['acp', '', 'agy acp', 'agy'],
  ['acp', '', '/opt/bin/agy acp', 'agy'],
  ['acp', 'codex', 'codex app-server', 'codex'],
  ['acp', '', 'opencode acp', 'script'],
])('%p of %p, run as %p, is read as %p', (method, driver, command, kind) => {
  expect(kindFor({ ...newCredential(), method, driver, command })).toBe(kind)
})
