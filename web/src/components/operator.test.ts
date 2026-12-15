import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import OperatorCard from './OperatorCard.vue'
import { resetWhoami } from '../whoami'

let role = 'admin'
const posts: { url: string; body: unknown }[] = []

beforeEach(() => {
  resetWhoami()
  role = 'admin'
  posts.length = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (url === '/api/whoami') return new Response(JSON.stringify({ role }), { status: 200 })
    if (String(url).includes('/settings')) {
      return new Response(JSON.stringify({
        path: '/x', rev: 't', ladder: '', managed: true, endpoints: [],
        consult: { key: false, on: false, model: '', today: 0, max: 2 },
        operator: { token: true, today: 1, max: 10 },
      }), { status: 200 })
    }
    if (init?.method === 'POST') {
      posts.push({ url: String(url), body: init.body ? JSON.parse(String(init.body)) : null })
      if (String(url).includes('/operator')) {
        return new Response(JSON.stringify({ answer: 'blocked on P1', today: 2, max: 10 }), { status: 200 })
      }
      if (String(url).includes('/inbox')) {
        return new Response(JSON.stringify({ message: 'Queued.' }), { status: 200 })
      }
    }
    return new Response(JSON.stringify({ error: 'no' }), { status: 404 })
  }))
})
afterEach(() => vi.unstubAllGlobals())

describe('OperatorCard', () => {
  it('shows for admin when token is ready', async () => {
    const w = mount(OperatorCard, { props: { name: 'alpha' } })
    await flushPromises()
    expect(w.text()).toContain('Claude operator')
    expect(w.text()).toContain('1/10 calls today')
    expect(w.findAll('.op-actions .btn').map((b) => b.text())).toEqual([
      'Why stuck?', 'Help set up', 'Harness ideas',
    ])
  })

  it('shows admin-only notice for viewer', async () => {
    role = 'viewer'
    resetWhoami()
    const w = mount(OperatorCard, { props: { name: 'alpha' } })
    await flushPromises()
    expect(w.text()).toContain('Admin only')
    expect(w.find('.op-actions').exists()).toBe(false)
  })

  it('posts stuck starter and can queue inbox hint', async () => {
    const w = mount(OperatorCard, { props: { name: 'alpha' } })
    await flushPromises()
    await w.findAll('.op-actions .btn')[0].trigger('click')
    await flushPromises()
    expect(posts[0]).toEqual({ url: '/api/projects/alpha/operator', body: { kind: 'stuck', text: '' } })
    expect(w.find('.op-answer').text()).toContain('blocked on P1')
    await w.find('.incid').setValue('P1')
    await w.findAll('.op-inbox .btn')[0].trigger('click')
    await flushPromises()
    expect(posts[1].url).toBe('/api/projects/alpha/inbox')
    expect(posts[1].body).toEqual({ kind: 'hint', id: 'P1', text: 'blocked on P1' })
  })

  it('posts setup starter and can queue a goal ticket', async () => {
    const w = mount(OperatorCard, { props: { name: 'alpha', page: true } })
    await flushPromises()
    await w.findAll('.op-actions .btn')[1].trigger('click')
    await flushPromises()
    expect(posts[0]).toEqual({ url: '/api/projects/alpha/operator', body: { kind: 'setup', text: '' } })
    await w.findAll('.op-inbox .btn')[1].trigger('click')
    await flushPromises()
    expect(posts[1].body).toEqual({ kind: 'goal', id: '', text: 'blocked on P1' })
  })
})
