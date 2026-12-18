import { describe, expect, it, test } from 'vitest'
import { createSSRApp, h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { markdown } from './markdown'
import { lineClass } from './format'

const html = (src: string) => renderToString(createSSRApp({ render: () => h('div', markdown(src)) }))

describe('markdown', () => {
  it('renders headings, boxes, code and links, never raw HTML', async () => {
    const out = await html('## Phase 1\n- [x] done `x`\n- [!] blocked\n<img src=x onerror=alert(1)>\n[a](javascript:alert(1))')
    expect(out).toContain('<h4 class="md-h">Phase 1</h4>')
    expect(out).toContain('<code>x</code>')
    expect(out).not.toContain('<img')
    expect(out).not.toContain('href="javascript')
  })
  it('joins wrapped list lines before parsing inline code', async () => {
    const out = await html('- [x] 0.1 add `a`\n  `b` and\n  + `c` compare\n')
    expect(out).toContain('<code>b</code>')
    expect(out).toContain('<code>c</code>')
    expect(out.match(/<li/g)!.length).toBe(1)
  })
  it('leaves underscores inside words alone', async () => {
    expect(await html('one OPS_PER_FRAME and _real_ italic')).toContain('OPS_PER_FRAME and <i>real</i>')
  })
})

describe('lineClass', () => {
  it('colours like the old dashboard', () => {
    expect(lineClass('[t] green: 1.2 thing')).toBe('g')
    expect(lineClass('[t] ABORT: 3 retries')).toBe('r')
    expect(lineClass('[t] WARN model')).toBe('y')
    expect(lineClass('[t] increment: 1.2')).toBe('b')
  })
})

test('[[wiki links]] render as links the Files page follows', async () => {
  const { inline } = await import('./markdown')
  const n = inline('see [[Tape loader|the loader]] now') as any[]
  const a = n.find((x) => typeof x !== 'string')
  expect(a.props['data-wiki']).toBe('Tape loader')
  expect(a.props.class).toBe('wikilink')
})
