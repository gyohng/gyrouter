import type { Meta } from '@/stores/config'

// What to paste into each client to point it at this router. What the metadata of the model does
// not know is left out.
type Snippet = (base: string, key: string, model: string, meta: Meta) => string

// pairs is the numbers that are known, as fields of JSON.
function pairs(numbers: Record<string, number>) {
  const known = Object.entries(numbers).filter(([, n]) => n)
  return known.map(([name, n]) => `"${name}": ${n}`)
}

const HELLO = '[{"role": "user", "content": "Say hello."}]'

function limited(context: number, output: number) {
  const known = pairs({ context, output }).join(', ')
  return known ? `{ "limit": { ${known} } }` : '{}'
}

// Without being told, pi offers no thinking and sends no pictures.
function listed(model: string, { context, maxOutput, reasoning, input }: Meta) {
  const known = pairs({ contextWindow: context, maxTokens: maxOutput })
  if (reasoning) known.push('"reasoning": true')
  if (input.includes('image')) known.push('"input": ["text", "image"]')

  return [`"id": "${model}"`, `"name": "${model}"`, ...known].join(', ')
}

// minds: it keeps a conversation within what the model takes, and guesses that where it is not told.
export const clients: { name: string; minds?: boolean; snippet: Snippet }[] = [
  {
    name: 'Claude Code',
    minds: true,
    snippet: (base, key, model, { context }) => `export ANTHROPIC_BASE_URL=${base}
export ANTHROPIC_AUTH_TOKEN=${key}
${context ? `export CLAUDE_CODE_MAX_CONTEXT_TOKENS=${context}\n` : ''}claude --model ${model}`,
  },
  {
    name: 'Codex',
    minds: true,
    snippet: (base, key, model, { context }) => `# ~/.codex/config.toml
model = "${model}"
${context ? `model_context_window = ${context}\n` : ''}model_provider = "gyrouter"

[model_providers.gyrouter]
name = "gyrouter"
base_url = "${base}/v1"
env_key = "GYROUTER_API_KEY"
wire_api = "responses"

# and in the shell
export GYROUTER_API_KEY=${key}`,
  },
  {
    name: 'opencode',
    minds: true,
    snippet: (base, key, model, { context, maxOutput }) => `// opencode.json
{
  "$schema": "https://opencode.ai/config.json",
  "model": "gyrouter/${model}",
  "provider": {
    "gyrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "gyrouter",
      "options": { "baseURL": "${base}/v1", "apiKey": "${key}" },
      "models": { "${model}": ${limited(context, maxOutput)} }
    }
  }
}`,
  },
  {
    name: 'pi',
    minds: true,
    snippet: (base, key, model, meta) => `// ~/.pi/agent/models.json
{
  "providers": {
    "gyrouter": {
      "name": "gyrouter",
      "baseUrl": "${base}/v1",
      "api": "openai-completions",
      "apiKey": "${key}",
      "models": [{ ${listed(model, meta)} }]
    }
  }
}`,
  },
  {
    name: 'OpenAI SDK',
    snippet: (base, key, model) => `from openai import OpenAI

client = OpenAI(base_url="${base}/v1", api_key="${key}")

reply = client.chat.completions.create(
    model="${model}",
    messages=${HELLO},
)
print(reply.choices[0].message.content)`,
  },
  {
    name: 'curl',
    snippet: (base, key, model) => `curl ${base}/v1/chat/completions \\
  -H "Authorization: Bearer ${key}" \\
  -H "Content-Type: application/json" \\
  -d '{"model": "${model}", "messages": ${HELLO}}'`,
  },
]
