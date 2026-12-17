import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SteerForm from './SteerForm.vue'
import TicketForm from './TicketForm.vue'
import TicketList from './TicketList.vue'
import ProjectControls from './ProjectControls.vue'
import { resetWhoami } from '../whoami'
import type { Ticket } from '../types'

let role = 'admin'
let posts: { url: string; body: any; headers: any }[] = []

beforeEach(() => {
  resetWhoami()
  posts = []
  role = 'admin'
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/whoami') return new Response(JSON.stringify({ role }), { status: 200 })
    posts.push({ url, body: init?.body ? JSON.parse(String(init.body)) : undefined, headers: init?.headers })
    return new Response(JSON.stringify({ message: 'Queued.' }), { status: 200 })
  }))
})
afterEach(() => vi.unstubAllGlobals())

describe('SteerForm', () => {
  it('keeps its text when the store updates', async () => {
    const Parent = { components: { SteerForm }, props: ['tick'], template: '<div><i>{{ tick }}</i><SteerForm name="x" /></div>' }
    const w = mount(Parent, { props: { tick: 1 } })
    await flushPromises()
    await w.find('textarea').setValue('half typed idea')
    await w.setProps({ tick: 2 })
    await w.setProps({ tick: 3 })
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe('half typed idea')
  })

  it('is plan-only: no ticket kinds', async () => {
    const w = mount(SteerForm, { props: { name: 'x' } })
    await flushPromises()
    const opts = w.findAll('select.kind option').map((o) => o.attributes('value'))
    expect(opts).toEqual(['add', 'hint', 'skip'])
  })

  it('hint sends the increment id', async () => {
    const w = mount(SteerForm, { props: { name: 'x' } })
    await flushPromises()
    await w.find('select.kind').setValue('hint')
    await w.find('input.incid').setValue('P14b.2')
    await w.find('textarea').setValue('try the other approach')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(posts[0].body).toEqual({ kind: 'hint', id: 'P14b.2', text: 'try the other approach' })
  })
})

describe('TicketForm', () => {
  it('files a bug with urgency as id', async () => {
    const w = mount(TicketForm, { props: { name: 'x' } })
    await flushPromises()
    await w.find('select.kind').setValue('bug')
    await w.find('select.urgency').setValue('urgent')
    await w.find('textarea').setValue('the logo is wrong')
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(posts).toHaveLength(1)
    expect(posts[0].url).toBe('/api/projects/x/inbox')
    expect(posts[0].body).toEqual({ kind: 'bug', id: 'urgent', text: 'the logo is wrong' })
    expect(posts[0].headers['X-OpenLoop']).toBe('1')
    expect((w.find('textarea').element as HTMLTextAreaElement).value).toBe('')
  })
})

describe('TicketList', () => {
  const sample: Ticket[] = [
    { id: 'T1', kind: 'bug', urgency: 'urgent', when: '2026-12-10 12:00', state: 'open', text: 'logo missing\non FX65' },
    { id: 'T2', kind: 'feature', urgency: 'normal', when: '2026-12-10 13:00', state: 'planned', text: 'add flags', planIds: ['3a', '3b'] },
    { id: 'T3', kind: 'bug', urgency: 'low', when: '2026-12-10 14:00', state: 'done', text: 'old' },
  ]

  it('compact mode hides closed tickets and counts open+planned', async () => {
    const linkStub = { template: '<a><slot /></a>' }
    const w = mount(TicketList, { props: { name: 'x', tickets: sample, mode: 'compact' }, global: { stubs: { RouterLink: linkStub } } })
    await flushPromises()
    expect(w.text()).toContain('2 open')
    expect(w.findAll('li').map((li) => li.classes().join(' ')).join('|')).toMatch(/open/)
    expect(w.text()).toContain('1 closed on Plan')
    expect(w.text()).not.toContain('old')
  })

  it('queues a note on an open ticket', async () => {
    const w = mount(TicketList, { props: { name: 'x', tickets: sample, mode: 'full' }, global: { stubs: { RouterLink: { template: '<a><slot /></a>' } } } })
    await flushPromises()
    const noteBtns = w.findAll('.ticket-actions .btn').filter((b) => b.text() === 'note')
    await noteBtns[0].trigger('click')
    await w.find('.ticket-action-form textarea').setValue('also on FX65')
    await w.find('.ticket-action-form .btn').trigger('click')
    await flushPromises()
    expect(posts[0].body).toEqual({ kind: 'note', id: 'T1', text: 'also on FX65' })
  })
})

describe('admin-only controls', () => {
  it('are hidden for viewers', async () => {
    role = 'viewer'
    const c = mount(ProjectControls, { props: { name: 'x' } })
    const s = mount(SteerForm, { props: { name: 'x' } })
    await flushPromises()
    expect(c.findAll('button')).toHaveLength(0)
    expect(s.find('form').exists()).toBe(false)
    role = 'admin'
  })

  it('show start, stop and restart for admins and confirm before restarting', async () => {
    resetWhoami()
    const confirm = vi.fn(() => false)
    vi.stubGlobal('confirm', confirm)
    const c = mount(ProjectControls, { props: { name: 'x' } })
    await flushPromises()
    expect(c.findAll('button').map((b) => b.text())).toEqual(['start', 'stop', 'restart'])
    await c.findAll('button')[2].trigger('click')
    expect(confirm).toHaveBeenCalled()
    expect(posts).toHaveLength(0) // declined
    confirm.mockReturnValue(true)
    await c.findAll('button')[2].trigger('click')
    await flushPromises()
    expect(posts[0].url).toBe('/api/projects/x/restart')
  })

  it('restartOnly shows just the restart button (header)', async () => {
    const c = mount(ProjectControls, { props: { name: 'x', restartOnly: true } })
    await flushPromises()
    expect(c.findAll('button').map((b) => b.text())).toEqual(['restart'])
  })
})
