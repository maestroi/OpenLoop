import { getCurrentScope, onScopeDispose, ref, type Ref } from 'vue'
import { getJSON, projectPath } from './api'
import type { Overview } from './types'

export const LOG_TAIL_MAX = 50
export const TIMELINE_MAX = 20

// Applies one SSE event to the overview (pure, so it can be tested without a connection).
export function applyEvent(o: Overview, type: string, data: any): void {
  switch (type) {
    case 'now': o.now = data; break
    case 'state': o.state = data; break
    case 'proof': o.proof = data; break
    case 'log': o.logTail = [...o.logTail, ...(data as string[])].slice(-LOG_TAIL_MAX); break
    case 'timeline': o.timeline = [...(data as Overview['timeline']), ...o.timeline].slice(0, TIMELINE_MAX); break
    case 'plan':
      o.done = data.done; o.open = data.open; o.blocked = data.blocked; o.next = data.next ?? []; o.tickets = data.tickets ?? []
      break
  }
}

const EVENTS = ['now', 'state', 'proof', 'log', 'timeline', 'plan']

export interface Handlers {
  onopen?: () => void
  onerror?: () => void
  onevent?: (type: string, data: any) => void
}

// connectEvents opens the project's SSE stream (EventSource reconnects on its own) and returns a function that closes it.
export function connectEvents(name: string, h: Handlers): () => void {
  const es = new EventSource(projectPath(name, '/events'))
  es.onopen = () => h.onopen?.()
  es.onerror = () => h.onerror?.()
  for (const t of EVENTS) es.addEventListener(t, (e: Event) => h.onevent?.(t, JSON.parse((e as MessageEvent).data)))
  const close = () => es.close()
  if (getCurrentScope()) onScopeDispose(close)
  return close
}

// useProject: the project's overview, kept current. The snapshot is fetched on every (re)connect, so after the server
// restarts (every deploy) the page catches up by itself.
export function useProject(name: string): { state: Ref<Overview | null>; connected: Ref<boolean>; error: Ref<string>; updatedAt: Ref<number> } {
  const state = ref<Overview | null>(null) as Ref<Overview | null>
  const connected = ref(false)
  const error = ref('')
  const updatedAt = ref(Date.now())
  const touch = () => { updatedAt.value = Date.now() }
  let reload: ReturnType<typeof setTimeout> | undefined
  const load = async () => {
    try { state.value = await getJSON<Overview>(projectPath(name)); error.value = ''; touch() } catch (e: any) { error.value = String(e.message ?? e) }
  }
  // uptime and the stats are formatted by the server: re-read the snapshot each minute too, so they never sit stale
  const every = setInterval(load, 60_000)
  if (getCurrentScope()) onScopeDispose(() => clearInterval(every))
  connectEvents(name, {
    onopen: () => { connected.value = true; load() },
    onerror: () => { connected.value = false },
    onevent: (t, data) => {
      if (state.value) { applyEvent(state.value, t, data); touch() }
      // milestones, stats and uptime come only with the snapshot: re-read it when the plan, state or proof moves
      if (t === 'plan' || t === 'state' || t === 'proof') { clearTimeout(reload); reload = setTimeout(load, 1500) }
    },
  })
  return { state, connected, error, updatedAt }
}
