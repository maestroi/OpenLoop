import { expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import InspectorText from './InspectorText.vue'

it('offers expansion only for clipped content and rechecks after resizing', async () => {
  let resize!: () => void
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { resize = callback }
    observe() {}
    disconnect() {}
  })
  try {
    const w = mount(InspectorText, {props:{text:'Long task'}})
    const el = w.get('.preview').element
    Object.defineProperty(el, 'scrollHeight', {value:120})
    resize()
    await nextTick()
    await w.get('button').trigger('click')
    expect(w.find('.preview').exists()).toBe(false)
    expect(w.get('button').attributes('aria-expanded')).toBe('true')
    await w.get('button').trigger('click')
    expect(w.find('.preview').exists()).toBe(true)
    Object.defineProperty(el, 'clientHeight', {value:120})
    resize()
    await nextTick()
    expect(w.find('button').exists()).toBe(false)
    w.unmount()
  } finally { vi.unstubAllGlobals() }
})
