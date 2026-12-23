import { expect, test } from 'bun:test'
import { allowing, allows, type Key } from '@/stores/config'

test('a key is allowed one more model, and nothing else changes', () => {
  const cases: [string[], string[] | undefined][] = [
    [['claude/*'], ['claude/*', 'glm/glm-5']],
    [['!glm/glm-5', '!kimi/*'], ['!kimi/*']],
    [
      ['claude/*', '!glm/glm-5'],
      ['claude/*', 'glm/glm-5'],
    ],
    [['!glm/glm-5'], []], // all of them
    [['!glm/*'], undefined], // that is for the operator to take apart
    [['claude/*', '!*-5'], undefined],
  ]

  for (const [models, now] of cases) {
    const key = { id: 'k', models } as Key
    expect(allows(key, 'glm/glm-5')).toBe(false)
    expect(allowing(key, 'glm/glm-5')?.models).toEqual(now)
  }
})
