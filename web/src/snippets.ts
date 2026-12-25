import type { Meta } from '@/stores/config'

// What to paste into each client to point it at this router. What is not known of the model is
// left out.
type About = Meta & { id: string; levels: string[] } // the efforts it accepts

// The first of the models is the one to begin with.
type Models = [About, ...About[]]
type Snippet = (base: string, key: string, models: Models) => string

// pairs is the numbers that are known, as fields of JSON.
function pairs(numbers: Record<string, number>) {
  const known = Object.entries(numbers).filter(([, n]) => n)
  return known.map(([name, n]) => `"${name}": ${n}`)
}

const USUAL = ['low', 'medium', 'high'] // the efforts of a model that thinks, where none are known

// lines puts each of the items on a line of its own, inside brackets that stand this deep.
function lines(items: string[], depth: number) {
  const pad = ' '.repeat(depth)
  return `\n${pad}  ${items.join(`,\n${pad}  `)}\n${pad}`
}

const HELLO = '[{"role": "user", "content": "Say hello."}]'

// opencode wants both limits or neither, and takes an output of 32,000 where it is not told.
// Version 1 offers thinking and pictures only when told; 2 takes it that pictures are fine, and
// offers no effort but those named.
function described({ context, maxOutput, reasoning, input, levels }: About) {
  const known: string[] = []
  if (context) known.push(`"limit": { "context": ${context}, "output": ${maxOutput || 32000} }`)
  if (reasoning) known.push('"reasoning": true')
  if (input.length) {
    const takes = input.includes('image') ? '"text", "image"' : '"text"'
    known.push(`"modalities": { "input": [${takes}] }`)
  }

  const efforts = levels.length || !reasoning ? levels : USUAL
  const variants = efforts.map(l => `"${l}": { "reasoningEffort": "${l}" }`)
  if (variants.length) known.push(`"variants": {${lines(variants, 10)}}`)

  return known.length ? `{${lines(known, 8)}}` : '{}'
}

// Without being told, pi offers no thinking and sends no pictures. It offers off to high to any
// model that thinks, and what is above only when told; null takes one away. Off, it names no effort,
// and the model may think all the same, unless told what to send.
function listed({ id, context, maxOutput, reasoning, input, levels, price }: About) {
  const known = pairs({ contextWindow: context, maxTokens: maxOutput })
  if (reasoning) known.push('"reasoning": true')
  if (input.includes('image')) known.push('"input": ["text", "image"]')

  const off = levels.includes('none') ? '"off": "none"' : '"off": null'
  const lacks = ['minimal', ...USUAL].filter(l => !levels.includes(l))
  const above = levels.filter(l => l === 'xhigh' || l === 'max')
  const map = [off, ...lacks.map(l => `"${l}": null`), ...above.map(l => `"${l}": "${l}"`)]
  if (levels.length) known.push(`"thinkingLevelMap": { ${map.join(', ')} }`)

  // It wants all four or none.
  if (price.input || price.output) {
    const { input, output, cacheRead, cacheWrite } = price
    const cost = { input, output, cacheRead: cacheRead || input, cacheWrite: cacheWrite || input }
    const fields = Object.entries(cost).map(([name, n]) => `"${name}": ${n}`)
    known.push(`"cost": { ${fields.join(', ')} }`)
  }

  return `{${lines([`"id": "${id}"`, `"name": "${id}"`, ...known], 8)}}`
}

// minds: it keeps a conversation within what the model takes, and guesses that where it is not told.
export const clients: { name: string; minds?: boolean; note?: string; snippet: Snippet }[] = [
  {
    // Its helpers ask for Haiku and the like by name, which are not here, unless they are held to
    // the model of the conversation.
    name: 'Claude Code',
    minds: true,
    note: 'This lasts as long as the terminal. To keep it, put the export lines in ~/.zshrc or ~/.bashrc, and start claude with the same --model. If env in ~/.claude/settings.json names another router, change it there: it wins over these lines.',
    snippet: (base, key, [{ id, context }]) => `export ANTHROPIC_BASE_URL=${base}
export ANTHROPIC_AUTH_TOKEN=${key}
export CLAUDE_CODE_SUBAGENT_MODEL_FORCE=1
${context ? `export CLAUDE_CODE_MAX_CONTEXT_TOKENS=${context}\n` : ''}claude --model '${id}'`,
  },
  {
    // Its own requests are tried again in silence, a stream with a word on the screen.
    name: 'Codex',
    minds: true,
    snippet: (base, key, [{ id, context }]) => `mkdir -p ~/.codex
cat > ~/.codex/gyrouter.config.toml <<'EOF'
model = "${id}"
${context ? `model_context_window = ${context}\n` : ''}model_provider = "gyrouter"

[model_providers.gyrouter]
name = "gyrouter"
base_url = "${base}/v1"
experimental_bearer_token = "${key}"
wire_api = "responses"
request_max_retries = 0
stream_max_retries = 10
EOF
codex --profile gyrouter`,
  },
  {
    name: 'opencode',
    minds: true,
    note: 'If the file is there already, add only the gyrouter part to its provider section, to keep the rest.',
    snippet: (base, key, models) => `// ~/.config/opencode/opencode.json
{
  "$schema": "https://opencode.ai/config.json",
  "model": "gyrouter/${models[0].id}",
  "provider": {
    "gyrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "gyrouter",
      "options": { "baseURL": "${base}/v1", "apiKey": "${key}" },
      "models": {
        ${models.map(m => `"${m.id}": ${described(m)}`).join(',\n        ')}
      }
    }
  }
}`,
  },
  {
    name: 'pi',
    minds: true,
    note: 'If the file is there already, add only the gyrouter part to its providers, to keep the rest. Then pick the model in pi with /model.',
    snippet: (base, key, models) => `// ~/.pi/agent/models.json
{
  "providers": {
    "gyrouter": {
      "name": "gyrouter",
      "baseUrl": "${base}/v1",
      "api": "openai-completions",
      "apiKey": "${key}",
      "models": [
        ${models.map(listed).join(',\n        ')}
      ]
    }
  }
}`,
  },
  {
    name: 'OpenAI SDK',
    snippet: (base, key, [{ id }]) => `from openai import OpenAI

client = OpenAI(base_url="${base}/v1", api_key="${key}")

reply = client.chat.completions.create(
    model="${id}",
    messages=${HELLO},
)
print(reply.choices[0].message.content)`,
  },
  {
    name: 'curl',
    snippet: (base, key, [{ id }]) => `curl ${base}/v1/chat/completions \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{"model": "${id}", "messages": ${HELLO}}'`,
  },
  {
    name: 'Other apps',
    note: 'If the app has no setting for effort, add the level to the model, as in name(high).',
    snippet: (base, key, models) => `Base URL: ${base}/v1
API key: ${key}
Model: ${models.map(m => m.id).join(', ')}`,
  },
]
