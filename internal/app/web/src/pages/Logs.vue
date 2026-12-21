<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getJSON, getText, projectPath } from '../api'
import { connectEvents } from '../store'
import LogView from '../components/LogView.vue'
import Transcript from '../components/Transcript.vue'
import SessionStats from '../components/SessionStats.vue'

const route = useRoute()
const router = useRouter()
const name = computed(() => String(route.params.name))
const lines = ref<string[]>([])
const follow = ref(true)
const phone = typeof window !== 'undefined' && window.matchMedia('(max-width: 700px)').matches
const errorsOnly = ref(false)
const lastHour = ref(phone) // phones: last hour by default so the stream fits a glance
const sessions = ref<{ id: string; title: string; date: string }[]>([])
const sessionsError = ref('')
const session = computed(() => String(route.query.session ?? ''))
const MAX = 5000

const error = ref('')
async function load() {
  let text: string
  try { text = await getText(projectPath(name.value, `/log?lines=${MAX}${errorsOnly.value ? '&errors=1' : ''}`)) } catch (e: any) { error.value = `Could not load the log: ${e.message || e}`; return } // keep the lines already shown
  error.value = ''
  lines.value = text.split('\n').filter((l) => l)
}
onMounted(async () => {
  load()
  sessions.value = await getJSON<typeof sessions.value>(projectPath(name.value, '/sessions')).catch((e) => { sessionsError.value = `Could not load the sessions: ${e.message || e}`; return [] })
})
watch(errorsOnly, load)
connectEvents(name.value, {
  onopen: load, // after a reconnect the lines in between are re-read
  onevent: (t, data) => { if (t === 'log' && !errorsOnly.value) lines.value = [...lines.value, ...data].slice(-MAX) },
})

const shown = computed(() => {
  if (!lastHour.value) return lines.value
  const cutoff = new Date(Date.now() - 3600_000)
  const pad = (n: number) => String(n).padStart(2, '0')
  const stamp = `${cutoff.getFullYear()}-${pad(cutoff.getMonth() + 1)}-${pad(cutoff.getDate())}T${pad(cutoff.getHours())}:${pad(cutoff.getMinutes())}:${pad(cutoff.getSeconds())}`
  return lines.value.filter((l) => l.startsWith('[') && l.slice(1, 20) >= stamp)
})
const pick = (id: string) => router.replace({ query: id ? { session: id } : {} })
</script>

<template>
  <main class="logs">
    <p v-if="error" class="msg bad" role="alert">{{ error }}</p>
    <LogView :name="name" :lines="shown" :follow="follow">
      <label><input type="checkbox" v-model="follow" /> follow</label>
      <label><input type="checkbox" v-model="errorsOnly" /> errors only</label>
      <label><input type="checkbox" v-model="lastHour" /> last hour</label>
    </LogView>
    <div class="sessions">
      <h2>Session transcripts</h2>
      <p v-if="sessionsError" class="msg bad" role="alert">{{ sessionsError }}</p>
      <ul>
        <li v-for="s in sessions" :key="s.id" :class="{ on: s.id === session }"><a href="#" @click.prevent="pick(s.id)">{{ s.title || s.id }}</a> <span class="dim">{{ s.date }}</span></li>
      </ul>
      <Transcript v-if="session" :name="name" :id="session" />
      <SessionStats :name="name" />
    </div>
  </main>
</template>
