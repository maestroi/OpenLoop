import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import Agent from './Agent.vue'
import { resetWhoami } from '../whoami'

afterEach(() => { vi.unstubAllGlobals(); resetWhoami() })

it('shows a denied command and allows it as a new turn', async () => {
  const posts: any[] = []
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    if (init?.method === 'POST') { posts.push({url, ...JSON.parse(String(init.body || '{}'))}); return Response.json({session:'s'}) }
    if (url === '/api/whoami') return Response.json({role:'admin'})
    const events = url.endsWith('since=0') ? [
      {kind:'you', text:'restart qwenban'},
      {kind:'tool', text:'$ systemctl --user status openloop@qwenban'},
      {kind:'result', text:'done · 2 turns'},
      {kind:'denied', text:'$ systemctl --user restart openloop@qwenban', allow:['Bash(systemctl --user restart openloop@qwenban)']},
    ] : []
    return Response.json({session:'s', busy:false, events, offset:100, dir:'/home/openloop/OpenLoop-dev'})
  })
  const w = mount(Agent, {global:{stubs:{Markdown:true}}})
  await flushPromises(); await flushPromises()
  expect(w.text()).toContain('$ systemctl --user status openloop@qwenban')
  expect(w.text()).toContain('Wants to run')
  await w.get('.denied button').trigger('click')
  await flushPromises()
  expect(posts[0]).toMatchObject({url:'/api/workspace/pilot', allow:['Bash(systemctl --user restart openloop@qwenban)']})
  expect(w.find('.denied button').exists()).toBe(false)
  w.unmount()
})
