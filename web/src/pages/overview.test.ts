import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Overview from './Overview.vue'
import { resetWhoami } from '../whoami'
import type { Overview as OverviewState } from '../types'

const snap = (over: Partial<OverviewState> = {}): OverviewState => ({
  name: 'alpha', state: 'stopped', ladder: 'p/m', rev: '', uptime: '', done: 1, open: 0, blocked: 0, milestones: null,
  stats: { greens: 0, capAborts: 0, medianCtx: '' }, now: null, next: [], tickets: [], proof: null, timeline: [], logTail: [],
  goals: [{ nn: '01', slug: 'i8080', finished: '2026-12-13', pr: 'https://example.invalid/pr/1' }],
  uses: ['chip'], usedBy: ['emu'],
  ...over,
})

let role = 'admin'
let body = snap()
let goalMd = '# Goal\n\nA CHIP-8 emulator people play in the browser.\n'

beforeEach(() => {
  resetWhoami()
  role = 'admin'
  body = snap()
  goalMd = '# Goal\n\nA CHIP-8 emulator people play in the browser.\n'
  vi.stubGlobal('matchMedia', vi.fn(() => ({
    matches: false,
    addEventListener() {},
    removeEventListener() {},
  })))
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url === '/api/whoami') return new Response(JSON.stringify({ role }), { status: 200 })
    if (String(url).includes('/events')) return new Response('', { status: 200 })
    if (String(url).includes('/files/goal')) return new Response(goalMd, { status: 200 })
    if (String(url).includes('/settings')) {
      return new Response(JSON.stringify({
        path: '/x', rev: 't', ladder: '', managed: true, endpoints: [],
        consult: { key: false, on: false, model: '', today: 0, max: 2 },
        operator: { token: false, today: 0, max: 10 },
      }), { status: 200 })
    }
    return new Response(JSON.stringify(body), { status: 200 })
  }))
  vi.stubGlobal('EventSource', class {
    onopen: (() => void) | null = null
    onerror: (() => void) | null = null
    addEventListener() {}
    close() {}
    constructor() { queueMicrotask(() => this.onopen?.()) }
  })
})
afterEach(() => vi.unstubAllGlobals())

async function mountOverview() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/p/:name/overview', component: Overview },
      { path: '/p/:name/settings', component: { template: '<div />' } },
    ],
  })
  await router.push('/p/alpha/overview')
  await router.isReady()
  const w = mount(Overview, { global: { plugins: [router], stubs: { RouterLink: RouterLinkStub } } })
  await flushPromises()
  return w
}

describe('Overview goals', () => {
  it('shows the current goal glance and opens a markdown modal', async () => {
    const w = await mountOverview()
    expect(w.find('.goal-glance').text()).toContain('A CHIP-8 emulator people play in the browser.')
    expect(w.find('.goal-dlg').exists()).toBe(false)
    await w.find('.goal-glance button').trigger('click')
    expect(w.find('.goal-dlg').exists()).toBe(true)
    expect(w.find('.goal-dlg .md').exists()).toBe(true)
  })

  it('lists goal history and uses / used-by links', async () => {
    const w = await mountOverview()
    expect(w.text()).toContain('Goal history')
    expect(w.text()).toContain('01-i8080')
    expect(w.text()).toContain('finished 2026-12-13')
    expect(w.text()).toContain('chip')
    expect(w.text()).toContain('emu')
  })

  it('shows start-next-goal form when stopped for admin', async () => {
    const w = await mountOverview()
    expect(w.find('form.next-goal').exists()).toBe(true)
    expect(w.find('form.next-goal button').text()).toMatch(/Start next goal/i)
  })

  it('links the repository and the current goal pull request', async () => {
    body = snap({ repo: 'https://github.com/o/r', pr: 'https://github.com/o/r/pulls?q=is%3Apr+head%3Ab' })
    const w = await mountOverview()
    const links = w.findAll('.repo-links a').map((a) => a.attributes('href'))
    expect(links).toEqual(['https://github.com/o/r', 'https://github.com/o/r/pulls?q=is%3Apr+head%3Ab'])
  })

  it('lists queued goals in order', async () => {
    body = snap({ queued: ['03-z80', '04-z80-software'] })
    const w = await mountOverview()
    expect(w.find('.queued').text()).toContain('1. 03-z80')
    expect(w.find('.queued').text()).toContain('2. 04-z80-software')
  })

  it('hides start-next-goal form while running', async () => {
    body = snap({ state: 'running' })
    const w = await mountOverview()
    expect(w.find('form.next-goal').exists()).toBe(false)
  })

  it('keeps Overview free of the Claude operator panel', async () => {
    const w = await mountOverview()
    expect(w.text()).not.toContain('Claude operator')
  })
})
