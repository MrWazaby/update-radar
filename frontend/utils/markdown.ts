function escapeHtml(value: string): string {
  return value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;')
}

function safeUrl(url: string): string {
  const trimmed = url.trim()
  if (/^https?:\/\//i.test(trimmed)) return trimmed
  return ''
}

function renderInline(value: string): string {
  let text = escapeHtml(value)
  text = text.replace(/`([^`]+)`/g, '<code>$1</code>')
  text = text.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
  text = text.replace(/__([^_]+)__/g, '<strong>$1</strong>')
  text = text.replace(/\*([^*\n]+)\*/g, '<em>$1</em>')
  text = text.replace(/_([^_\n]+)_/g, '<em>$1</em>')
  text = text.replace(/\[([^\]]+)\]\(([^)]+)\)/g, (_match, label: string, url: string) => {
    const href = safeUrl(url)
    if (!href) return label
    return `<a href="${escapeHtml(href)}" target="_blank" rel="noopener noreferrer nofollow">${label}</a>`
  })
  return text
}

export function renderMarkdown(source: string): string {
  if (!source) return ''
  const lines = source.replaceAll('\r\n', '\n').split('\n')
  const html: string[] = []
  let inUl = false
  let inOl = false
  let inQuote = false
  let paragraph: string[] = []

  function flushParagraph() {
    if (paragraph.length) {
      html.push(`<p>${paragraph.map(renderInline).join('<br>')}</p>`)
      paragraph = []
    }
  }
  function closeLists() {
    if (inUl) { html.push('</ul>'); inUl = false }
    if (inOl) { html.push('</ol>'); inOl = false }
  }
  function closeQuote() {
    if (inQuote) { html.push('</blockquote>'); inQuote = false }
  }

  for (const rawLine of lines) {
    const line = rawLine.trimEnd()
    const trimmed = line.trim()

    if (!trimmed) {
      flushParagraph()
      closeLists()
      closeQuote()
      continue
    }

    const heading = /^(#{1,4})\s+(.+)$/.exec(trimmed)
    if (heading?.[1] && heading[2]) {
      flushParagraph()
      closeLists()
      closeQuote()
      const level = Math.min(heading[1].length + 2, 4)
      html.push(`<h${level}>${renderInline(heading[2])}</h${level}>`)
      continue
    }

    if (/^(-{3,}|\*{3,}|_{3,})$/.test(trimmed)) {
      flushParagraph()
      closeLists()
      closeQuote()
      html.push('<hr>')
      continue
    }

    const quote = /^>\s?(.*)$/.exec(trimmed)
    if (quote?.[1] !== undefined) {
      flushParagraph()
      closeLists()
      if (!inQuote) { html.push('<blockquote>'); inQuote = true }
      html.push(`<p>${renderInline(quote[1])}</p>`)
      continue
    }
    closeQuote()

    const ulItem = /^[-*+]\s+(.+)$/.exec(trimmed)
    if (ulItem?.[1]) {
      flushParagraph()
      if (inOl) { html.push('</ol>'); inOl = false }
      if (!inUl) { html.push('<ul>'); inUl = true }
      html.push(`<li>${renderInline(ulItem[1])}</li>`)
      continue
    }

    const olItem = /^\d+[.)]\s+(.+)$/.exec(trimmed)
    if (olItem?.[1]) {
      flushParagraph()
      if (inUl) { html.push('</ul>'); inUl = false }
      if (!inOl) { html.push('<ol>'); inOl = true }
      html.push(`<li>${renderInline(olItem[1])}</li>`)
      continue
    }

    closeLists()
    paragraph.push(line)
  }

  flushParagraph()
  closeLists()
  closeQuote()
  return html.join('\n')
}
