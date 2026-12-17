import { afterEach, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import App from './App.vue'
import Operator from './pages/Operator.vue'
import { resetWhoami } from './whoami'

vi.mock('./store', () => ({ useProject: () => ({}) }))

afterEach(() => {
  resetWhoami()
  sessionStorage.clear()
  vi.unstubAllGlobals()
})

it('collapses the project, keeps the chat draft across pages and isolates other projects', async () => {
  vi.stubGlobal('fetch', async (url: string) => Response.json(
    url === '/api/whoami' ? {role:'admin'} :
    url === '/api/projects' ? [{name:'one'}, {name:'two'}] :
    {operator:{codex:true,today:0,max:10}}
  ))
  const router = createRouter({history:createMemoryHistory(),routes:[
    {path:'/p/:name/operator',component:Operator},
    {path:'/p/:name/proof',component:{template:'<main>Checks</main>'}},
  ]})
  await router.push('/p/one/operator')
  const w = mount(App, {attachTo:document.body, global:{plugins:[router]}})
  try {
    await flushPromises()
    expect(w.get('.tree nav').isVisible()).toBe(true)
    await w.get('.branch').trigger('click')
    expect(w.get('.tree nav').isVisible()).toBe(false)
    expect(w.get('#chat-links').isVisible()).toBe(false)
    await w.get('.branch').trigger('click')
    await w.get('textarea').setValue('draft for one')
    await router.push('/p/one/proof')
    expect(w.get('.crumb').text()).toContain('Proof')
    expect(w.get('.branch').attributes('aria-expanded')).toBe('true')
    await router.push('/p/one/operator')
    expect(w.get('textarea').element.value).toBe('draft for one')
    await router.push('/p/two/operator')
    await flushPromises()
    expect(w.get('textarea').element.value).toBe('')
    expect(w.findAll('#chat-links .chat-new')).toHaveLength(1)
  } finally { w.unmount() }
})
