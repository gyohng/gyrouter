import { expect, test } from 'bun:test'
import { quoted } from '@/attach'

const files: [string, number[]][] = [
  ['UTF-8', [0x4d, 0xc3, 0xbc]],
  ['Windows-1252', [0x4d, 0xfc]],
  ['UTF-16', [0xff, 0xfe, 0x4d, 0, 0xfc, 0]],
  ['UTF-16 the other way', [0xfe, 0xff, 0, 0x4d, 0, 0xfc]],
]

test.each(files)('a text file in %s is read', async (_, bytes) => {
  const file = new File([new Uint8Array(bytes)], 'a.csv')
  expect(await quoted(file)).toBe('a.csv\n\n```csv\nMü\n```\n')
})

test('what is not text is refused', async () => {
  const file = new File([new Uint8Array([0x89, 0x50, 0, 0xff])], 'a.png')
  await expect(quoted(file)).rejects.toThrow('not text')
})
