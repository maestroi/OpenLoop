import { ref } from 'vue'
import { getJSON } from './api'

// The server decides who may write; this only decides what to show. The API still refuses a viewer's POSTs.
const role = ref<'' | 'viewer' | 'admin'>('')
let pending: Promise<void> | null = null

export function useWhoami() {
  pending ??= getJSON<{ role: 'viewer' | 'admin' }>('/api/whoami').then((r) => { role.value = r.role }, () => { pending = null })
  return { role, isAdmin: () => role.value === 'admin' }
}

export function resetWhoami() {
  role.value = ''
  pending = null
}
