import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ProofRow from './ProofRow.vue'
import ProofList from './ProofList.vue'
import LogView from './LogView.vue'
import type { ProofRow as Row } from '../types'

const row = (o: Partial<Row>): Row => ({ check: 'c', pass: true, ran: true, ...o })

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
    await w.find('.head').trigger('click')
    expect(w.find('.diff').exists()).toBe(true)
    expect(w.findAll('.history li')).toHaveLength(3)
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
