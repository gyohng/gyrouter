import { expect, test } from 'bun:test'
import { answered, asked } from '@/said'

const sse = (...events: unknown[]) => events.map(e => `data: ${JSON.stringify(e)}\n\n`).join('')

const results = [
  { role: 'user', content: [{ type: 'text', text: 'Weather in Paris?' }] },
  { role: 'assistant', content: [{ type: 'tool_use', name: 'weather', input: {} }] },
  { role: 'user', content: [{ type: 'tool_result', content: 'sun' }] },
]

test('what was asked is the last thing the user said', () => {
  const cut = '{"messages":[{"role":"user","content":"Fi\n… 900 bytes …\nrst {"},'

  for (const [body, said] of [
    ['{"messages":[{"role":"user","content":"hi"}]}', 'hi'],
    [JSON.stringify({ messages: results }), 'Weather in Paris?'],
    ['{"input":"hello"}', 'hello'],
    ['{"input":["a","b"]}', 'b'],
    ['{"input":[{"role":"user","content":[{"type":"input_text","text":"yo"}]}]}', 'yo'],
    ['{"prompt":"Once"}', 'Once'],
    [`${cut}{"role":"user","content":"a \\"}\\" b"}],"stream":true}`, 'a "}" b'],
    ['{"model":"x"}', ''],
    ['not JSON', ''],
  ]) {
    expect(asked(body)).toBe(said!)
  }
})

const call = { name: 'now', input: '{"a":1}' }

test('an answer reads the same from any API, whole or streamed', () => {
  const said = { text: 'Hi there', calls: [call] }
  const tool = { index: 0, function: { name: 'now', arguments: '{"a":1}' } }
  const ended = { type: 'function_call', name: 'now', arguments: '{"a":1}' }
  const message = { type: 'message', content: [{ type: 'output_text', text: 'Hi there' }] }

  for (const body of [
    JSON.stringify({ choices: [{ message: { content: 'Hi there', tool_calls: [tool] } }] }),
    sse(
      { choices: [{ delta: { role: 'assistant', content: 'Hi ' } }] },
      { choices: [{ delta: { content: 'there' } }] },
      { choices: [{ delta: { tool_calls: [{ index: 0, function: { name: 'now' } }] } }] },
      { choices: [{ delta: { tool_calls: [{ index: 0, function: { arguments: '{"a":' } }] } }] },
      { choices: [{ delta: { tool_calls: [{ index: 0, function: { arguments: '1}' } }] } }] },
      { choices: [], usage: {} }
    ) + 'data: [DONE]\n\n',
    JSON.stringify({
      content: [
        { type: 'thinking', thinking: 'hm' },
        { type: 'text', text: 'Hi there' },
        { type: 'tool_use', name: 'now', input: { a: 1 } },
      ],
    }),
    sse(
      { type: 'message_start', message: { content: [] } },
      { type: 'content_block_start', content_block: { type: 'text', text: '' } },
      { type: 'content_block_delta', delta: { type: 'text_delta', text: 'Hi there' } },
      { type: 'content_block_start', content_block: { type: 'tool_use', name: 'now', input: {} } },
      { type: 'content_block_delta', delta: { type: 'input_json_delta', partial_json: '{"a":1}' } },
      { type: 'message_delta', delta: { stop_reason: 'tool_use' } }
    ),
    JSON.stringify({ output: [{ type: 'reasoning', summary: [] }, message, ended] }),
    sse(
      { type: 'response.output_text.delta', delta: 'Hi there' },
      { type: 'response.output_item.done', item: message },
      { type: 'response.output_item.done', item: ended },
      { type: 'response.completed', response: { output: [message, ended] } }
    ),
  ]) {
    expect(answered(body)).toEqual(said)
  }
})

test('a stream that lost its middle says so', () => {
  const [a, b] = ['Hi', 'there'].map(content => sse({ choices: [{ delta: { content } }] }))
  expect(answered(`${a}data: {"cho\n… 99 bytes …\nx"}\n\n${b}`).text).toBe('Hi … there')
  expect(answered('').text).toBe('')
})
