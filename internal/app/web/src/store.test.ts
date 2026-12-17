import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'
import { applyEvent, useProject } from './store'
import type { Overview } from './types'

const snapshot = (): Overview => ({
  name: 'x', state: 'running', ladder: '', rev: '', uptime: '', done: 1, open: 1, blocked: 0, milestones: null,
  stats: { greens: 0, capAborts: 0, medianCtx: '' }, now: null, next: [], tickets: [], proof: null, timeline: [], logTail: [],
  goals: [], uses: [], usedBy: [],
})

class MockES {
  static last: MockES
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  listeners: Record<string, (e: MessageEvent) => void> = {}
  closed = false
  constructor(public url: string) { MockES.last = this }
  addEventListener(t: string, fn: (e: MessageEvent) => void) { this.listeners[t] = fn }
  close() { this.closed = true }
  emit(t: string, data: unknown) { this.listeners[t](new MessageEvent(t, { data: JSON.stringify(data) })) }
}

describe('store', () => {
  let fetchMock: ReturnType<typeof vi.fn>
  beforeEach(() => {
    fetchMock = vi.fn(async () => new Response(JSON.stringify(snapshot()), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('EventSource', MockES)
  })
  afterEach(() => vi.unstubAllGlobals())

  it('merges log events and caps LogTail at 50', () => {
    const o = snapshot()
    applyEvent(o, 'log', Array.from({ length: 40 }, (_, i) => `a${i}`))
    applyEvent(o, 'log', Array.from({ length: 30 }, (_, i) => `b${i}`))
    expect(o.logTail).toHaveLength(50)
    expect(o.logTail[49]).toBe('b29')
    expect(o.logTail[0]).toBe('a20')
  })

  it('merges now, state and plan events', () => {
    const o = snapshot()
    applyEvent(o, 'state', 'stopped')
    applyEvent(o, 'plan', { done: 5, open: 2, blocked: 1, next: [], tickets: [] })
    expect([o.state, o.done, o.open, o.blocked]).toEqual(['stopped', 5, 2, 1])
  })

  it('reconnect re-fetches the snapshot', async () => {
    const scope = effectScope()
    const p = scope.run(() => useProject('x'))!
    const es = MockES.last
    expect(es.url).toBe('/api/projects/x/events')
    es.onopen!()
    await vi.waitFor(() => expect(p.state.value).not.toBeNull())
    es.onerror!()
    expect(p.connected.value).toBe(false)
    es.onopen!()
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(p.connected.value).toBe(true)
    es.emit('log', ['hello'])
    await nextTick()
    expect(p.state.value!.logTail).toEqual(['hello'])
    scope.stop()
    expect(es.closed).toBe(true)
  })
})
