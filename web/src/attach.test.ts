import { beforeEach, expect, test } from 'bun:test'
import { quoted } from '@/attach'

// Bun has no language of its own.
function speak(...languages: string[]) {
  Object.defineProperty(navigator, 'languages', { value: languages, configurable: true })
}

beforeEach(() => speak('de-DE'))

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

  const photo = new File([new Uint8Array(600_000)], 'a.jpg')
  await expect(quoted(photo)).rejects.toThrow('not text')

  const long = new File(['a'.repeat(600_000)], 'a.log')
  await expect(quoted(long)).rejects.toThrow('over 500 kB')
})

const russian = [{ languages: ['ru-RU'] }, { languages: ['en-US', 'en', 'ru'] }]

test.each(russian)('a file is read in the code page of $languages', async ({ languages }) => {
  speak(...languages)
  const file = new File([new Uint8Array([0xcf, 0xf0, 0xe8])], 'a.csv')
  expect(await quoted(file)).toContain('При')
})
