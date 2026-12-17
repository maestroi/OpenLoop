import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ChatAllowance from './ChatAllowance.vue'

afterEach(() => vi.unstubAllGlobals())

it('separates local calls and provider windows and hides expired readings', async () => {
  const at = Math.floor(Date.now()/1000)
  vi.stubGlobal('fetch', async () => Response.json({
    models: {Codex:{model:'astra',effort:'low'},Claude:{model:'opus',effort:'medium'}},
    Codex:{at,windows:[{usedPercent:72,windowDurationMins:300,resetsAt:at+900}]},
    Claude:{at,windows:[{usedPercent:98,windowDurationMins:300,resetsAt:at-10}]},
  }))
  const w = mount(ChatAllowance,{props:{provider:'Codex',today:2,max:10,revision:0}})
  await flushPromises()
  expect(w.text()).toContain('28% left')
  expect(w.text()).toContain('2/10 calls')
  await w.setProps({provider:'Claude'})
  expect(w.text()).toContain('opus')
  expect(w.text()).not.toContain('% left')
  w.unmount()
})
