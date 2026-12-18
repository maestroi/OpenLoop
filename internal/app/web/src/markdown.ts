import { h, type VNode } from 'vue'

// A small Markdown renderer that builds VNodes, never HTML strings: file and plan text can not inject markup.
// Covers what the loop's files use: headings, lists (with [ ]/[x]/[!]/[~] boxes), fenced code, quotes, tables,
// rules, paragraphs; inline code, bold, italic, http(s) links and [[wiki links]].

type Node = VNode | string

const inlineRe = /(`[^`]+`)|(\*\*[^*]+\*\*)|(\*[^*\s][^*]*\*|(?<![\w])_[^_\s][^_]*_(?![\w]))|(\[[^\]]+\]\((https?:\/\/[^)\s]+)\))|(\[\[([^\]|]+)(?:\|[^\]]+)?\]\])/g

export function inline(text: string): Node[] {
  const out: Node[] = []
  let last = 0
  for (const m of text.matchAll(inlineRe)) {
    if (m.index! > last) out.push(text.slice(last, m.index))
    const t = m[0]
    if (m[1]) out.push(h('code', t.slice(1, -1)))
    else if (m[2]) out.push(h('b', inline(t.slice(2, -2))))
    else if (m[3]) out.push(h('i', inline(t.slice(1, -1))))
    else if (m[4]) out.push(h('a', { href: m[5], target: '_blank', rel: 'noopener noreferrer' }, inline(t.slice(1, t.indexOf(']')))))
    else if (m[6]) out.push(h('a', { href: '#', class: 'wikilink', 'data-wiki': m[7].trim() }, m[7].trim())) // [[Title]] (Obsidian): the Files page opens it
    last = m.index! + t.length
  }
  if (last < text.length) out.push(text.slice(last))
  return out
}

const box: Record<string, string> = { ' ': '☐', x: '☑', X: '☑', '!': '⊘', '~': '◐' }

export function markdown(src: string): VNode[] {
  const lines = src.replace(/\r/g, '').split('\n')
  const out: VNode[] = []
  let i = 0
  while (i < lines.length) {
    const l = lines[i]
    const t = l.trim()
    if (t === '') { i++; continue }
    if (t.startsWith('```')) {
      const code: string[] = []
      for (i++; i < lines.length && !lines[i].trim().startsWith('```'); i++) code.push(lines[i])
      out.push(h('pre', { class: 'md-code' }, code.join('\n')))
      i++
      continue
    }
    const hd = /^(#{1,6})\s+(.*)$/.exec(t)
    if (hd) { out.push(h('h' + Math.min(hd[1].length + 2, 6), { class: 'md-h' }, inline(hd[2]))); i++; continue }
    if (/^(-{3,}|\*{3,})$/.test(t)) { out.push(h('hr')); i++; continue }
    if (t.startsWith('|')) {
      const rows: string[][] = []
      for (; i < lines.length && lines[i].trim().startsWith('|'); i++) {
        const cells = lines[i].trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim())
        if (!cells.every((c) => /^:?-{2,}:?$/.test(c))) rows.push(cells)
      }
      out.push(h('table', { class: 'md-table' }, rows.map((r, ri) => h('tr', r.map((c) => h(ri === 0 ? 'th' : 'td', inline(c)))))))
      continue
    }
    if (t.startsWith('>')) {
      const q: string[] = []
      for (; i < lines.length && lines[i].trim().startsWith('>'); i++) q.push(lines[i].trim().replace(/^>\s?/, ''))
      out.push(h('blockquote', markdown(q.join('\n'))))
      continue
    }
    // "+" is not a bullet here: the loop's files wrap prose like "+ `evidence.min` compare" onto indented lines
    const li = /^(\s*)([-*]|\d+[.)])\s+(.*)$/
    if (li.test(l)) {
      const items: { indent: number; text: string }[] = []
      for (; i < lines.length; i++) {
        const m = li.exec(lines[i])
        if (m) { items.push({ indent: Math.floor(m[1].replace(/\t/g, '  ').length / 2), text: m[3] }); continue }
        // an indented continuation joins the previous item (inline markup is parsed after joining)
        if (lines[i].trim() && /^\s+/.test(lines[i])) { items[items.length - 1].text += ' ' + lines[i].trim(); continue }
        break
      }
      out.push(h('ul', { class: 'md-list' }, items.map(({ indent, text }) => {
        let mark: Node[] = []
        const b = /^\[([ xX!~])\]\s*(.*)$/.exec(text)
        if (b) { mark = [h('span', { class: 'md-box s' + (b[1] === ' ' ? 'o' : b[1] === '!' ? 'b' : b[1] === '~' ? 'p' : 'd') }, box[b[1]] + ' ')]; text = b[2] }
        return h('li', { style: { marginLeft: indent * 1.2 + 'rem' } }, [...mark, ...inline(text)])
      })))
      continue
    }
    const para: string[] = []
    for (; i < lines.length && lines[i].trim() && !/^(#{1,6}\s|```|>|\||\s*([-*]|\d+[.)])\s)/.test(lines[i]); i++) para.push(lines[i].trim())
    if (!para.length) { para.push(t); i++ }
    out.push(h('p', inline(para.join(' '))))
  }
  return out
}
