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
    [`${cut}{"role":"assistant","content":[{"input":{"role":"user","content":"no"}}]}]}`, ''],
    ['{"messages":[{"input":"\n… 9 bytes …\n","x":{"role":"user","content":"no"}}]}]}', ''],
    ['{"messages":{"role":"user","content":"hi"}}', ''],
    ['{"model":"x"}', ''],
    ['not JSON', ''],
  ]) {
    expect(asked(body)).toBe(said!)
  }
})

const call = { name: 'now', input: '{"a":1}' }

test('an answer reads the same from any API, whole or streamed', () => {
  const said = { text: 'Hi there', calls: [call], isShort: false }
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

test('refusals, custom tools and the first of several answers are read', () => {
  const custom = { index: 0, custom: { name: 'patch', input: '*** Begin' } }
  const calls = [{ name: 'patch', input: '*** Begin' }]

  for (const [body, said] of [
    [{ choices: [{ message: { content: null, refusal: 'No.' } }] }, { text: 'No.', calls: [] }],
    [{ choices: [{ message: { tool_calls: [custom] } }] }, { text: '', calls }],
    [{ output: [{ type: 'custom_tool_call', ...calls[0] }] }, { text: '', calls }],
  ]) {
    expect(answered(JSON.stringify(body))).toMatchObject(said!)
  }

  const two = sse(
    { choices: [{ index: 0, delta: { content: 'Red' } }] },
    { choices: [{ index: 1, delta: { content: 'Blue' } }] },
    { choices: [{ index: 0, delta: { content: ' fox' } }] }
  )
  expect(answered(two).text).toBe('Red fox')
  expect(answered('data: {"choices":\ndata: [{"text":"hi"}]}\n\n').text).toBe('hi')
})

test('a stream that lost its middle says so', () => {
  const [a, b] = ['Hi', 'there'].map(content => sse({ choices: [{ delta: { content } }] }))
  expect(answered(`${a}data: {"cho\n… 99 bytes …\nx"}\n\n${b}`).text).toBe('Hi … there')
  expect(answered('').text).toBe('')
  expect(answered('{"choices":[{"mess\n… 99 bytes …\nage"}]}').text).toBe('')

  // The rest of a call that began in the cut is not added to the one before it.
  const block = { type: 'content_block_start', content_block: { type: 'tool_use', name: 'now' } }
  const more = { type: 'content_block_delta', delta: { partial_json: '{"a"' } }
  const spliced = `${sse(block, more)}data: {\n… 99 bytes …\n}\n\n${sse(more)}`
  expect(answered(spliced).calls).toEqual([{ name: 'now', input: '{"a" … ' }])

  // It is marked where it was made, in the text after a call.
  const words = { type: 'content_block_delta', delta: { text: 'Hi' } }
  const after = answered(`${sse(block, more, words)}data: {\n… 99 bytes …\n}\n\n${sse(words)}`)
  expect(after).toMatchObject({ text: 'Hi … Hi', calls: [{ name: 'now', input: '{"a"' }] })

  const whole = { type: 'message', content: [{ text: 'All of it' }] }
  const ended = sse({ type: 'response.completed', response: { output: [whole] } })
  expect(answered(`data: {\n… 99 bytes …\n}\n\n${ended}`).text).toBe('All of it')
})

test('an answer that met the limit on its tokens is known for one', () => {
  const incomplete = { incomplete_details: { reason: 'max_output_tokens' }, output: [] }

  for (const body of [
    JSON.stringify({ choices: [{ message: { content: null }, finish_reason: 'length' }] }),
    JSON.stringify({ content: [], stop_reason: 'max_tokens' }),
    JSON.stringify(incomplete),
    sse({ choices: [{ delta: {}, finish_reason: 'length' }] }, { choices: [] }),
    sse({ type: 'message_delta', delta: { stop_reason: 'max_tokens' } }),
    sse({ type: 'response.incomplete', response: incomplete }),
  ]) {
    expect(answered(body)).toEqual({ text: '', calls: [], isShort: true })
  }
})

test('calls are read from a stream that broke off, or does not count them', () => {
  const item = { type: 'function_call', name: 'now', arguments: '{}' }
  const ended = sse({ type: 'response.output_item.done', item })
  const named = sse(
    { choices: [{ delta: { tool_calls: [{ function: { name: 'now', arguments: '' } }] } }] },
    { choices: [{ delta: { tool_calls: [{ function: { arguments: '{}' } }] } }] }
  )

  for (const body of [ended, named]) {
    expect(answered(body).calls).toEqual([{ name: 'now', input: '{}' }])
  }
})

test('a transcription is read, whole or as a stream that ends by saying it all again', () => {
  const stream = sse(
    { type: 'transcript.text.delta', delta: 'Hello ' },
    { type: 'transcript.text.delta', delta: 'there' },
    { type: 'transcript.text.done', text: 'Hello there' }
  )

  for (const body of [JSON.stringify({ text: 'Hello there' }), stream]) {
    expect(answered(body).text).toBe('Hello there')
  }
})
