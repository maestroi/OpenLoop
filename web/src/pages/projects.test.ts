import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import Projects from './Projects.vue'
import CreateProject from './CreateProject.vue'
import { resetWhoami } from '../whoami'

let role = 'viewer'
const rows = [
  { name: 'alpha', state: 'running', done: 6, open: 3, blocked: 1, now: 'increment: 7.1 wire the PPU', ladder: 'p/m', provider: 'p' },
  { name: 'beta', state: 'stopped', done: 0, open: 0, blocked: 0, now: '' },
]

beforeEach(() => {
  resetWhoami()
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const body = url === '/api/whoami' ? { role } : url === '/api/projects' ? rows : url === '/api/models' ? ['p/m', 'p/n'] : {}
    return new Response(JSON.stringify(body), { status: 200 })
  }))
})
afterEach(() => vi.unstubAllGlobals())

const mountPage = async (hash = '') => {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/projects', component: Projects }, { path: '/projects/new', component: CreateProject }],
  })
  await router.push(`/projects${hash}`)
  await router.isReady()
  return mount({template:'<router-view />'}, {
    global: {
      plugins: [router],
      stubs: { RouterLink: RouterLinkStub },
    },
  })
}

describe('Projects', () => {
  it('lists cards with state, progress and now line', async () => {
    const w = await mountPage()
    await flushPromises()
    const cards = w.findAll('.pcard')
    expect(cards).toHaveLength(2)
    expect(cards[0].text()).toContain('alpha')
    expect(cards[0].find('.pill').text()).toBe('running')
    expect(cards[0].text()).toContain('6 done')
    expect(cards[0].text()).toContain('7.1 wire the PPU')
    expect((cards[0].find('.bar i.done').element as HTMLElement).style.width).toBe('60%')
  })

  it('viewer sees no Start/Stop and no create entry', async () => {
    const w = await mountPage()
    await flushPromises()
    expect(w.findAll('button').map((b) => b.text()).filter((t) => /start|stop|connect|new project/i.test(t))).toEqual([])
    expect(w.find('form.newproject').exists()).toBe(false)
  })

  it('admin sees Stop/Start and opens create from the header button', async () => {
    role = 'admin'
    const w = await mountPage()
    await flushPromises()
    const cards = w.findAll('.pcard')
    expect(cards[0].findAll('button').map((b) => b.text())).toContain('stop')
    expect(cards[1].findAll('button').map((b) => b.text())).toContain('start')
    expect(w.find('form.newproject').exists()).toBe(false)
    await w.find('.plist-head .btn').trigger('click')
    await flushPromises()
    expect(w.find('form.newproject').exists()).toBe(true)
    role = 'viewer'
  })

  it('admin opens create from #new', async () => {
    role = 'admin'
    const w = await mountPage('#new')
    await flushPromises()
    expect(w.find('form.newproject').exists()).toBe(true)
    role = 'viewer'
  })
})
