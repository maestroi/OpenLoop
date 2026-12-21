import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import App from '../App.vue'
import { router } from '../router'
import { resetWhoami } from '../whoami'
import ProjectCard from '../components/ProjectCard.vue'
import TicketList from '../components/TicketList.vue'

let replies: Record<string, () => Response>
let posts: string[]
let w: VueWrapper<any> | undefined
const json = (v: unknown) => new Response(JSON.stringify(v))
const down = () => new Response('{"error":"backend down"}', { status: 503 })

beforeEach(() => {
  resetWhoami()
  posts = []
  replies = {}
  vi.stubGlobal('EventSource', class { addEventListener() {} close() {} })
  vi.stubGlobal('matchMedia', () => ({ matches: false }))
  vi.stubGlobal('scrollTo', () => {})
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    if (init?.method === 'POST') posts.push(url)
    if (url === '/api/whoami') return json({ role: 'admin' })
    const hit = Object.keys(replies).find((k) => url.split('?')[0] === k)
    return hit ? replies[hit]() : json([])
  }))
})
afterEach(() => { w?.unmount(); w = undefined; vi.unstubAllGlobals() })

async function open(path: string) {
  await router.push(path)
  if (!w) w = mount(App, { global: { plugins: [router] } })
  await vi.dynamicImportSettled()
  await flushPromises()
  return w.find('.content')
}

it('Projects: a server error is not an empty list', async () => {
  replies['/api/projects'] = down
  let c = await open('/projects')
  expect(c.text()).toContain('backend down')
  expect(c.text()).not.toContain('No projects yet')
  w!.unmount(); w = undefined
  replies['/api/projects'] = () => json([])
  c = await open('/projects')
  expect(c.text()).toContain('No projects yet')
})

it('Logs: a failed fetch says so', async () => {
  replies['/api/projects/x/log'] = down
  expect((await open('/p/x/logs')).text()).toContain('Could not load the log: backend down')
})

it('Files: missing and unavailable differ, and Wiki gets its own list', async () => {
  replies['/api/projects/x/files/plan'] = down
  replies['/api/projects/x/files/wiki%3AINDEX'] = () => new Response('404', { status: 404 })
  let c = await open('/p/x/files')
  expect(c.text()).toContain('Could not load it: backend down')
  expect(c.find('.flist').text()).toContain('TRY-IT.md')
  c = await open('/p/x/wiki')
  expect(c.find('.flist').text()).toBe('Index')
  expect(c.text()).toContain('no wiki yet')
})

it('ProjectCard: a waiting loop offers Stop, after a confirmation', async () => {
  const confirm = vi.fn(() => false)
  vi.stubGlobal('confirm', confirm)
  const p = { name: 'x', state: 'waiting', done: 0, open: 1, blocked: 0, now: '' }
  w = mount(ProjectCard, { props: { p, models: [] } as any, global: { plugins: [router] } })
  await flushPromises()
  const buttons = w.findAll('.pactions button')
  expect(buttons.map((b) => b.text())).toEqual(['stop'])
  await buttons[0].trigger('click')
  expect(confirm).toHaveBeenCalled()
  expect(posts).toEqual([])
  confirm.mockReturnValue(true)
  await buttons[0].trigger('click')
  expect(posts).toEqual(['/api/projects/x/stop'])
})

it('TicketList: the reply outlives the form', async () => {
  replies['/api/projects/x/inbox'] = () => json({ message: 'Queued, but the loop could not start: busy' })
  w = mount(TicketList, { props: { name: 'x', tickets: [], mode: 'full' }, global: { plugins: [router] } })
  await flushPromises()
  await w.find('h2 button').trigger('click')
  await w.find('.ticket-form textarea').setValue('broken')
  await w.find('.ticket-form').trigger('submit')
  await flushPromises()
  expect(w.find('.ticket-form').exists()).toBe(false)
  expect(w.text()).toContain('could not start: busy')
})
