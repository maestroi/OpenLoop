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

// useProject: the project's overview, kept current. The snapshot is fetched on every (re)connect, so after the server
// restarts (every deploy) the page catches up by itself.
export function useProject(name: string): { state: Ref<Overview | null>; connected: Ref<boolean>; error: Ref<string> } {
  const state = ref<Overview | null>(null) as Ref<Overview | null>
  const connected = ref(false)
  const error = ref('')
  const load = async () => {
    try { state.value = await getJSON<Overview>(projectPath(name)); error.value = '' } catch (e: any) { error.value = String(e.message ?? e) }
  }
  const es = new EventSource(projectPath(name, '/events'))
  es.onopen = () => { connected.value = true; load() }
  es.onerror = () => { connected.value = false } // EventSource reconnects on its own
  for (const t of EVENTS) {
    es.addEventListener(t, (e: Event) => {
      if (state.value) applyEvent(state.value, t, JSON.parse((e as MessageEvent).data))
    })
  }
  if (getCurrentScope()) onScopeDispose(() => es.close())
  return { state, connected, error }
}
