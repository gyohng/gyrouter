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
md.renderer.rules.table_open = () => '<div class="scroll"><table>'
md.renderer.rules.table_close = () => '</table></div>'

export function rendered(text: string) {
  return md.render(text)
}
