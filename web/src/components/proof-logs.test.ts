import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ProofRow from './ProofRow.vue'
import ProofList from './ProofList.vue'
import ProofCard from './ProofCard.vue'
import EvidenceViewer from './EvidenceViewer.vue'
import LogView from './LogView.vue'
import type { ProofRow as Row } from '../types'

const row = (o: Partial<Row>): Row => ({ check: 'c', pass: true, ran: true, ...o })

describe('EvidenceViewer', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows ours, reference, diff, and fetched report text', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('metric 42\n', { status: 200, headers: { 'Content-Type': 'text/plain' } })))
    const w = mount(EvidenceViewer, {
      props: { name: 'proj', row: row({ check: 'flags', ours: 'flags.png', ref: 'flags.ref.png', report: 'flags.txt' }) },
    })
    expect(w.find('[aria-labelledby="ev-title"]').exists()).toBe(true)
    expect(w.find('#ev-title').text()).toContain('flags')
    expect(w.find('img[alt="ours"]').exists()).toBe(true)
    expect(w.find('img[alt="reference"]').exists()).toBe(true)
    expect(w.find('.diff').exists()).toBe(true)
    await flushPromises()
    expect(w.find('pre.report').text()).toContain('metric 42')
    expect(fetch).toHaveBeenCalledWith(expect.stringContaining('/evidence?p=proj&f=flags.txt'), expect.anything())
  })

  it('emits close on Escape and Close button', async () => {
    const w = mount(EvidenceViewer, { props: { name: 'x', row: row({ ours: 'a.png' }) } })
    await w.find('button[aria-label="Close"]').trigger('click')
    expect(w.emitted('close')).toHaveLength(1)
    await w.find('dialog').trigger('keydown.escape')
    expect(w.emitted('close')).toHaveLength(2)
  })
})

describe('ProofRow', () => {
  it('shows ratchet metric and trend arrow', () => {
    const t = mount(ProofRow, { props: { name: 'x', row: row({ check: 'flags', metric: 160, trend: [120, 160] }) } }).text()
    expect(t).toContain('ratchet')
    expect(t).toContain('160')
    expect(t).toContain('↑')
  })
  it('shows plain pass and fail', () => {
    expect(mount(ProofRow, { props: { name: 'x', row: row({}) } }).text()).toContain('pass')
    expect(mount(ProofRow, { props: { name: 'x', row: row({ pass: false }) } }).text()).toContain('fail')
  })
  it('opens history and a diff overlay on click when both frames exist', async () => {
    const w = mount(ProofRow, { props: { name: 'x', row: row({ ours: 'c.png', ref: 'c.ref.png', trend: [1, 2, 3] }) } })
    expect(w.find('.diff').exists()).toBe(false)
    await w.find('tr.proofrow').trigger('click')
    expect(w.find('.diff').exists()).toBe(true)
    expect(w.findAll('.history li')).toHaveLength(3)
  })
  it('opens EvidenceViewer when a frame is clicked', async () => {
    const w = mount(ProofRow, { props: { name: 'x', row: row({ ours: 'c.png', ref: 'c.ref.png' }) }, attachTo: document.body })
    expect(w.findComponent(EvidenceViewer).exists()).toBe(false)
    await w.find('.frames').trigger('click')
    expect(w.findComponent(EvidenceViewer).exists()).toBe(true)
    w.unmount()
  })
})

describe('ProofCard', () => {
  it('opens EvidenceViewer when a frame is clicked', async () => {
    const w = mount(ProofCard, { props: { name: 'x', proof: row({ ours: 'c.png' }) } })
    expect(w.findComponent(EvidenceViewer).exists()).toBe(false)
    await w.find('.frames').trigger('click')
    expect(w.findComponent(EvidenceViewer).exists()).toBe(true)
  })
})

describe('ProofRow retired', () => {
  it('shows a retired check as retired, with what replaced it', () => {
    const w = mount(ProofRow, { props: { name: 'x', row: row({ check: 'm1', ran: true, pass: false, retired: 'superseded by m11: Esc returns to the list' }) } })
    expect(w.find('.pill').text()).toBe('retired')
    expect(w.find('.retired').text()).toContain('superseded by m11')
  })
})

describe('ProofList', () => {
  it('folds unlabelled frames behind show (N)', async () => {
    const rows = [row({ check: 'a' }), row({ check: 'u1.png', unlabelled: true, ours: 'u1.png' }), row({ check: 'u2.png', unlabelled: true, ours: 'u2.png' })]
    const w = mount(ProofList, { props: { name: 'x', rows } })
    expect(w.findAll('.proofrow')).toHaveLength(1)
    const btn = w.find('button.fold')
    expect(btn.text()).toContain('show (2)')
    await btn.trigger('click')
    expect(w.findAll('.proofrow')).toHaveLength(3)
  })

  it('shows each play-test folder as its own section, newest first and open', () => {
    const shot = (g: string, c: string) => row({ check: c, unlabelled: true, group: g, report: `${g}/${c}` })
    const rows = [shot('ux/1213-1100-a', '01-start.txt'), shot('ux/1213-1500-b', '01-start.txt'), shot('ux/1213-1500-b', '02-dir.txt')]
    const w = mount(ProofList, { props: { name: 'x', rows } })
    const s = w.findAll('details.session')
    expect(s).toHaveLength(2)
    expect(s[0].find('summary').text()).toBe('play test · 1213-1500-b · 2 screenshots')
    expect(s[0].attributes('open')).toBeDefined()
    expect(s[1].attributes('open')).toBeUndefined()
    expect(w.find('button.fold').exists()).toBe(false)
  })

  it('groups labelled checks by milestone and sorts fails first', () => {
    const rows = [
      row({ check: 'ok-m2', milestone: 'M2', pass: true }),
      row({ check: 'fail-m1', milestone: 'M1', pass: false }),
      row({ check: 'ok-m1', milestone: 'M1', pass: true }),
      row({ check: 'bare', pass: true }),
    ]
    const w = mount(ProofList, { props: { name: 'x', rows } })
    const titles = w.findAll('.proof-group-title').map((n) => n.text())
    expect(titles[0]).toContain('M1')
    expect(titles[1]).toContain('M2')
    expect(titles[2]).toContain('No milestone')
    const m1Names = w.findAll('.proof-group')[0].findAll('.proofrow .name').map((n) => n.text())
    expect(m1Names[0]).toBe('fail-m1')
    expect(m1Names[1]).toBe('ok-m1')
  })

  it('filters by statusFilter', () => {
    const rows = [
      row({ check: 'a', pass: true }),
      row({ check: 'b', pass: false }),
      row({ check: 'c', ran: false, pass: false }),
    ]
    const w = mount(ProofList, { props: { name: 'x', rows, statusFilter: 'fail' } })
    expect(w.findAll('.proofrow')).toHaveLength(1)
    expect(w.find('.proofrow .name').text()).toBe('b')
  })
})

describe('LogView', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('renders "<script>" as text, creating no element', () => {
    const w = mount(LogView, { props: { name: 'x', lines: ['<script>alert(1)</script>'] } })
    expect(w.find('script').exists()).toBe(false)
    expect(w.find('.log').text()).toContain('<script>alert(1)</script>')
    expect(w.find('.log').html()).toContain('&lt;script&gt;')
  })

  it('copy last 200 lines writes exactly 200 lines', async () => {
    const writeText = vi.fn(async () => {})
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const lines = Array.from({ length: 300 }, (_, i) => `line ${i}`)
    const w = mount(LogView, { props: { name: 'x', lines } })
    await w.find('button.copy200').trigger('click')
    expect(writeText).toHaveBeenCalledTimes(1)
    const text = (writeText.mock.calls[0] as unknown as [string])[0]
    expect(text.split('\n')).toHaveLength(200)
    expect(text.split('\n')[0]).toBe('line 100')
    expect(text.split('\n')[199]).toBe('line 299')
  })
})
