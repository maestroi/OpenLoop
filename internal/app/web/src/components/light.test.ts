import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import LightCard from './LightCard.vue'
import { resetWhoami } from '../whoami'

const light: any = {
  line: 'light · round 2 of at most 4', round: 1, max: 4, part: 0,
  steps: [
    { kind: 'build', part: 0, start: 1000, end: 2500, state: 'done', faults: [], pics: [] },
    { kind: 'round', n: 1, part: 0, start: 2500, end: 3580, state: 'done', pics: ['ux/a/look-1-phone-open.png'],
      faults: [{ text: 'the button covers the clock', state: 'fixed' }, { text: 'no New mark', state: 'back' }] },
    { kind: 'fix', part: 0, start: 3580, end: 3980, state: 'done', faults: [], pics: [], left: [{ text: 'names are cut', why: 'the same before' }] },
    { kind: 'round', n: 2, part: 0, start: 3980, state: 'running', faults: [], pics: [] },
  ],
}
let sent: any[] = []
beforeEach(() => {
  resetWhoami(); sent = []
  vi.stubGlobal('confirm', () => true)
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: any) => {
    if (url === '/api/whoami') return new Response(JSON.stringify({ role: 'admin' }))
    sent.push([url, JSON.parse(init.body)])
    return new Response(JSON.stringify({ message: 'goes on with a full plan' }))
  }))
})
afterEach(() => vi.unstubAllGlobals())

describe('LightCard', () => {
  it('shows each step, what a round found and what became of it', async () => {
    const w = mount(LightCard, { props: { o: { name: 'oe' } as any, light } })
    const rows = w.findAll('.light-row').map((r) => r.text())
    expect(rows[0]).toContain('Build'); expect(rows[0]).toContain('25m00s')
    expect(rows[1]).toContain('2 faults')
    expect(rows[3]).toContain('Round 2'); expect(rows[3]).toContain('a visitor tries it')
    expect(w.findAll('.light-faults li').map((l) => l.text())).toEqual(['fixed the button covers the clock', 'came back no New mark', 'left as is names are cut Why: the same before'])
    expect(w.find('.light-pics img').attributes()).toMatchObject({ src: '/evidence?p=oe&f=ux%2Fa%2Flook-1-phone-open.png', alt: 'phone open' })
    w.unmount()
  })
  it('opens a picture over the page and turns to the next', async () => {
    const proto = HTMLDialogElement.prototype as any // jsdom has no showModal
    proto.showModal = function () { this.open = true }
    proto.close = function () { this.open = false; this.dispatchEvent(new Event('close')) }
    const two = { ...light, steps: [{ ...light.steps[1], pics: ['ux/a/look-1-phone-open.png', 'ux/a/look-2-desktop-tree.png'] }] }
    const w = mount(LightCard, { props: { o: { name: 'oe' } as any, light: two } })
    await w.find('.light-pics a').trigger('click')
    await flushPromises()
    expect((w.find('.pic-dlg').element as HTMLDialogElement).open).toBe(true)
    expect(w.find('.pic-dlg').text()).toContain('1 of 2')
    await w.find('.pic-dlg').trigger('keydown', { key: 'ArrowRight' })
    expect(w.find('.pic-dlg img').attributes('alt')).toBe('desktop tree')
    await w.findAll('.pic-dlg button').find((b) => b.text() === 'Close')!.trigger('click')
    expect(w.find('.pic-dlg').exists()).toBe(false)
    w.unmount()
  })
  it('switches to a full plan', async () => {
    const w = mount(LightCard, { props: { o: { name: 'oe' } as any, light } })
    await flushPromises()
    await w.findAll('button').find((b) => b.text().includes('full plan'))!.trigger('click')
    await flushPromises()
    expect(sent).toEqual([['/api/projects/oe/mode', { mode: 'plan' }]])
    expect(w.text()).toContain('goes on with a full plan')
    w.unmount()
  })
  it('says why it stopped, and offers no plan once it is done', async () => {
    const w = mount(LightCard, { props: { o: { name: 'oe' } as any, light: { ...light, end: 'the same fault came back twice' } } })
    expect(w.find('.light-end').text()).toContain('the same fault came back twice')
    await w.setProps({ light: { ...light, end: 'met' } })
    await flushPromises()
    expect(w.text()).not.toContain('full plan')
    w.unmount()
  })
})
