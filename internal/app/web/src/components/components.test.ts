import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import HeaderStrip from './HeaderStrip.vue'
import NowCard from './NowCard.vue'
import type { Overview } from '../types'

const base = (): Overview => ({
  name: 'x', state: 'running', ladder: 'a,b', rev: '', uptime: '1h', done: 2, open: 3, blocked: 1, milestones: null,
  stats: { greens: 4, capAborts: 1, medianCtx: '31k' }, now: null, next: [], tickets: [], proof: null, timeline: [], logTail: [],
  goals: [], uses: [], usedBy: [],
})

describe('HeaderStrip', () => {
  it('renders one chip per milestone with state class and hides the row when milestones is null', () => {
    const o = base()
    expect(mount(HeaderStrip, { props: { o } }).find('.chips').exists()).toBe(false)
    o.milestones = [{ id: 'M1', title: 'a', state: 'done' }, { id: 'M2', title: 'b', state: 'active' }, { id: 'M3', title: 'c', state: 'todo' }]
    const chips = mount(HeaderStrip, { props: { o } }).findAll('.chip')
    expect(chips.map((c) => c.text())).toEqual(['M1a', 'M2b', 'M3c'])
    expect(chips.map((c) => c.classes()[1])).toEqual(['done', 'active', 'todo'])
    o.milestones = [{ id: 'M1', title: 'a', state: 'done', at: '27m' }, { id: 'DONE', title: 'goal met', state: 'done', at: '3h27m' }]
    const timed = mount(HeaderStrip, { props: { o } }).findAll('.chip')
    expect(timed.map((c) => c.find('.at').text())).toEqual(['27m', '3h27m'])
    expect(timed[0].attributes('title')).toContain('27m into the run')
    expect(timed[0].attributes('to')).toBe(`/p/${encodeURIComponent(o.name)}/proof?m=M1`)
  })
  it('shows a compact online/offline pill that does not wrap "model"', () => {
    const o = { ...base(), endpointUp: true }
    const w = mount(HeaderStrip, { props: { o } })
    expect(w.find('.pill.endpoint').text()).toMatch(/●\s*online/)
    expect(w.find('.pill.endpoint').text()).not.toContain('model')
    o.endpointUp = false
    expect(mount(HeaderStrip, { props: { o } }).find('.pill.endpoint').text()).toMatch(/●\s*offline/)
  })
})

describe('NowCard', () => {
  it('shows "stopped" when now is null', () => {
    expect(mount(NowCard, { props: { now: null, state: 'stopped' } }).text()).toContain('stopped')
    expect(mount(NowCard, { props: { now: null } }).text()).toContain('stopped')
  })
  it('shows the session when there is one', () => {
    const now = { role: 'increment', model: 'm', increment: '1.1 do it', started: 0, steps: 3, tools: 2, ctx: 45000, ctxCap: 90000, calls: ['read x'], buildsOn: true }
    const t = mount(NowCard, { props: { now, state: 'running' } }).text()
    expect(t).toContain('1.1 do it')
    expect(t).toContain('45.0k / 90.0k')
    expect(t).toContain('builds on')
  })
})
