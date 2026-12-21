// What to paste into each client to point it at this router.

// context is the model's window when its metadata knows it, and 0 otherwise.
type Snippet = (base: string, key: string, model: string, context: number) => string

const HELLO = '[{"role": "user", "content": "Say hello."}]'

export const clients: { name: string; snippet: Snippet }[] = [
  {
    name: 'Claude Code',
    snippet: (base, key, model, context) => `export ANTHROPIC_BASE_URL=${base}
export ANTHROPIC_AUTH_TOKEN=${key}
${context ? `export CLAUDE_CODE_MAX_CONTEXT_TOKENS=${context}\n` : ''}claude --model ${model}`,
  },
  {
    name: 'Codex',
    snippet: (base, key, model) => `# ~/.codex/config.toml
model = "${model}"
model_provider = "gyrouter"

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
    snippet: (base, key, model) => `// opencode.json
{
  "$schema": "https://opencode.ai/config.json",
  "model": "gyrouter/${model}",
  "provider": {
    "gyrouter": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "gyrouter",
      "options": { "baseURL": "${base}/v1", "apiKey": "${key}" },
      "models": { "${model}": {} }
    }
  }
}`,
  },
  {
    name: 'pi',
    snippet: (base, key, model) => `// ~/.pi/agent/models.json
{
  "providers": {
    "gyrouter": {
      "name": "gyrouter",
      "baseUrl": "${base}/v1",
      "api": "openai-completions",
      "apiKey": "${key}",
      "models": [{ "id": "${model}", "name": "${model}" }]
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
