import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import Chat from './Chat.vue'

afterEach(() => { vi.unstubAllGlobals(); sessionStorage.clear() })

function stub(sessions: any[], events: any[]) {
  const posts: any[] = []
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    if (init?.method === 'POST') { posts.push({url, ...JSON.parse(String(init.body || '{}'))}); return Response.json({session:'11111111-2222-4333-8444-555555555555'}) }
    if (url.startsWith('/api/workspace/pilot?scope=')) return Response.json({sessions, claude:true, codex:false, local:url.includes('demo') ? 'qwen4/qwen4-35b-a3b' : ''})
    if (url.startsWith('/api/workspace/pilot?session=')) return Response.json({busy:false, events:url.endsWith('since=0') ? events : [], offset:100})
    return Response.json({})
  })
  return posts
}
const mountChat = (name: string) => mount(Chat, {props:{name}, global:{stubs:{Markdown:true, RouterLink:true, ChatAllowance:true}}})

it('resumes the latest session and allows a denied command as a new turn', async () => {
  const posts = stub([{id:'aaaaaaaa-2222-4333-8444-555555555555', provider:'Claude', title:'restart qwenban', busy:false}], [
    {kind:'you', text:'restart qwenban'},
    {kind:'tool', text:'$ systemctl --user status openloop@qwenban'},
    {kind:'result', text:'done · 2 turns'},
    {kind:'denied', text:'$ systemctl --user restart openloop@qwenban', allow:['Bash(systemctl --user restart openloop@qwenban)']},
  ])
  const w = mountChat('')
  await flushPromises(); await flushPromises()
  expect(w.text()).toContain('$ systemctl --user status openloop@qwenban')
  await w.get('.denied button').trigger('click')
  await flushPromises()
  expect(posts[0]).toMatchObject({url:'/api/workspace/pilot', id:'aaaaaaaa-2222-4333-8444-555555555555', allow:['Bash(systemctl --user restart openloop@qwenban)']})
  expect(w.find('.denied button').exists()).toBe(false)
  w.unmount()
})

it('starts a project chat on the local model', async () => {
  const posts = stub([], [])
  const w = mountChat('demo')
  await flushPromises()
  expect(w.text()).toContain('What should we look at in demo?')
  const local = w.findAll('.provider button').find(b => b.text().startsWith('Local'))!
  await local.trigger('click')
  await w.get('textarea').setValue('why is it stuck?')
  await w.get('form').trigger('submit')
  await flushPromises()
  expect(posts[0]).toMatchObject({url:'/api/workspace/pilot', name:'demo', provider:'Local', text:'why is it stuck?'})
  w.unmount()
})
