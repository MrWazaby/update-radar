import { describe, expect, it } from 'vitest'
import { renderMarkdown } from '~/utils/markdown'

describe('markdown rendering', () => {
  it('renders bold, italic, and inline code', () => {
    const html = renderMarkdown('This is **bold** and *italic* with `code`.')
    expect(html).toContain('<strong>bold</strong>')
    expect(html).toContain('<em>italic</em>')
    expect(html).toContain('<code>code</code>')
  })

  it('renders links with safe https URLs only', () => {
    const html = renderMarkdown('[docs](https://example.com/docs)')
    expect(html).toContain('<a href="https://example.com/docs"')
    expect(html).toContain('target="_blank"')
    expect(html).toContain('rel="noopener noreferrer nofollow"')
  })

  it('strips unsafe link URLs', () => {
    const html = renderMarkdown('[click](javascript:alert(1))')
    expect(html).not.toContain('<a ')
    expect(html).not.toContain('javascript:')
    expect(html).toContain('click')
  })

  it('escapes raw HTML to prevent injection', () => {
    const html = renderMarkdown('<script>alert(1)</script>')
    expect(html).not.toContain('<script>')
    expect(html).toContain('&lt;script&gt;')
  })

  it('escapes HTML inside code spans', () => {
    const html = renderMarkdown('`<img src=x onerror=alert(1)>`')
    expect(html).not.toContain('<img')
    expect(html).toContain('&lt;img')
  })

  it('renders unordered and ordered lists', () => {
    const html = renderMarkdown('- first\n- second\n\n1. one\n2. two')
    expect(html).toContain('<ul>')
    expect(html).toContain('<li>first</li>')
    expect(html).toContain('<li>second</li>')
    expect(html).toContain('<ol>')
    expect(html).toContain('<li>one</li>')
    expect(html).toContain('<li>two</li>')
  })

  it('renders headings, blockquotes, and horizontal rules', () => {
    const html = renderMarkdown('## Summary\n\n> quoted text\n\n---')
    expect(html).toContain('<h4>Summary</h4>')
    expect(html).toContain('<blockquote>')
    expect(html).toContain('quoted text')
    expect(html).toContain('<hr>')
  })

  it('returns empty string for empty input', () => {
    expect(renderMarkdown('')).toBe('')
  })

  it('preserves line breaks within a paragraph', () => {
    const html = renderMarkdown('line one\nline two')
    expect(html).toContain('<br>')
  })
})
