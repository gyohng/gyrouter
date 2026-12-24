import hljs from 'highlight.js/lib/common'
import MarkdownIt from 'markdown-it'

// A model's words are not trusted: HTML in them shows as text, which is markdown-it's default.
const md = new MarkdownIt({ linkify: true })

md.renderer.rules.link_open = (tokens, i, options, _, self) => {
  tokens[i]!.attrSet('target', '_blank')
  tokens[i]!.attrSet('rel', 'noopener noreferrer')

  return self.renderToken(tokens, i, options)
}

// A picture is a link to it: loading it would tell its host of the chat.
md.renderer.rules.image = (tokens, i) => {
  const src = String(tokens[i]!.attrGet('src'))
  const name = md.utils.escapeHtml(tokens[i]!.content || src)

  return `<a href="${md.utils.escapeHtml(src)}" target="_blank" rel="noopener noreferrer">${name}</a>`
}

// Code states its own direction, for dir=auto to go by the words around it.
const code = md.renderer.rules.code_inline!
md.renderer.rules.code_inline = (tokens, i, ...rest) => {
  tokens[i]!.attrSet('dir', 'ltr')
  return code(tokens, i, ...rest)
}

// Code under its language's name, with a button the page copies it by.
md.renderer.rules.fence = (tokens, i) => {
  const { info, content } = tokens[i]!
  const language = info.trim().split(/\s+/)[0]!

  const code = hljs.getLanguage(language)
    ? hljs.highlight(content, { language }).value
    : md.utils.escapeHtml(content)

  const head = `<header>${md.utils.escapeHtml(language)}<button type="button">Copy</button></header>`
  return `<div class="fence">${head}<pre class="code">${code}</pre></div>`
}

// Wide tables scroll by themselves.
md.renderer.rules.table_open = () => '<div class="scroll" dir="auto"><table>'
md.renderer.rules.table_close = () => '</table></div>'

// blocks renders every paragraph, list, table and so on by itself. Each is one element.
export function blocks(text: string) {
  const env = {},
    tokens = md.parse(text, env),
    html: string[] = []

  let from = 0,
    depth = 0

  tokens.forEach((t, i) => {
    if (!depth && t.nesting === 1) t.attrSet('dir', 'auto') // Arabic and Hebrew begin at the right

    depth += t.nesting
    if (depth > 0) return

    html.push(md.renderer.render(tokens.slice(from, i + 1), md.options, env))
    from = i + 1
  })

  return html
}
