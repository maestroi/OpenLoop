import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import OperatorChat from './OperatorChat.vue'

vi.mock('../store', () => ({ useProject: () => ({}) }))
afterEach(() => {
  sessionStorage.clear()
  vi.unstubAllGlobals()
})

it('keeps follow-ups in their thread, locks provider, and isolates benchmark history', async () => {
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
  expect(w.get('select').attributes('disabled')).toBeDefined()
  w.unmount()
  w = open()
  await flushPromises()
  await ask('Why?')
  expect(calls[1]).toMatchObject({url:'/api/projects/demo/chat',provider:'Codex',history:[['Where?','Check P1']]})
  await w.get('.chat-new').trigger('click')
  await w.findAll('.modes button')[1].trigger('click')
  await w.get('select').setValue('Claude')
  await ask('Compare')
  expect(calls[2]).toMatchObject({scope:'Benchmark',provider:'Claude',history:[]})
  w.unmount()
})
