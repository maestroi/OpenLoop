import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import OperatorChat from './OperatorChat.vue'

vi.mock('../store', () => ({ useProject: () => ({}) }))
afterEach(() => {
  sessionStorage.clear()
  vi.unstubAllGlobals()
})

it('keeps follow-ups in their thread, switches providers, and isolates benchmark history', async () => {
  const calls: any[] = []
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    if (init?.body) {
      calls.push({url, ...JSON.parse(String(init.body))})
      return Response.json({answer:'Check P1', today:1})
    }
    return Response.json({operator:{token:true,codex:true,max:10,today:0}})
  })
  const open = () => mount(OperatorChat, {props:{name:'demo'},global:{stubs:{RouterLink:true}}})
  let w = open()
  await flushPromises()
  async function ask(question: string) {
    await w.get('textarea').setValue(question)
    await w.get('form').trigger('submit')
    await flushPromises()
  }
  await ask('Where?')
  expect(w.findAll('.provider button')[1].attributes('disabled')).toBeUndefined()
  await w.findAll('.provider button')[1].trigger('click')
  expect(w.findAll('.provider button')[1].attributes('aria-pressed')).toBe('true')
  w.unmount()
  w = open()
  await flushPromises()
  await ask('Why?')
  expect(calls[0]).toMatchObject({provider:'Claude'})
  expect(calls[1]).toMatchObject({url:'/api/projects/demo/chat',provider:'Codex',history:[['Where?','Check P1']]})
  expect(w.text()).toContain('Codex · Project')
  expect(w.text()).toContain('Claude · Project')
  await w.get('.chat-new').trigger('click')
  await w.findAll('.modes button')[1].trigger('click')
  await w.findAll('.provider button')[1].trigger('click')
  expect(w.findAll('.provider button')[1].attributes('aria-pressed')).toBe('true')
  await ask('Compare')
  expect(calls[2]).toMatchObject({scope:'Benchmark',provider:'Codex',history:[]})
  await ask('/ticket Fix a regression')
  expect(w.text()).toContain('observation only')
  expect(calls).toHaveLength(3)
  w.unmount()
})

it('uses workspace chat without a project and opens a ticket for review without posting', async () => {
  const calls: string[] = []
  vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
    if (init?.body) {
      calls.push(url)
      expect(JSON.parse(String(init.body)).kind).toBe('goal')
      return Response.json({answer:'# Goal\nBuild a CLI', today:1})
    }
    if (url === '/api/projects') return Response.json([{name:'alpha'}])
    return Response.json({operator:{token:false,codex:true,max:10,today:0}})
  })
  const w = mount(OperatorChat, {props:{name:''},global:{stubs:{RouterLink:true}}})
  await flushPromises()
  await w.get('textarea').setValue('/goal a CLI')
  await w.get('form').trigger('submit')
  await flushPromises()
  expect(w.find('.handoff').exists()).toBe(true)
  await w.get('textarea').setValue('/ticket preserve commas')
  await w.get('form').trigger('submit')
  await flushPromises()
  expect(w.get('.ticket-review').text()).toContain('Choose a project')
  expect(calls).toEqual(['/api/workspace/chat'])
  w.unmount()
})
