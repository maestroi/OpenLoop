<script setup lang="ts">
// The Agent: the owner's Claude Code session on the VM (pilot.go). One continuing session with tools; commands outside
// the safe list come back as denials the owner can allow here. The page polls the session log; a turn keeps running
// when the page closes or the web service restarts.
import { nextTick, onMounted, onUnmounted, ref } from 'vue'
import { getJSON, post } from '../api'
import { useWhoami } from '../whoami'
import Markdown from '../components/Markdown.vue'

type Event = { kind: 'you'|'text'|'tool'|'output'|'result'|'denied'|'error'; text: string; allow?: string[] }
type State = { session: string; busy: boolean; events: Event[]; offset: number; dir: string }
const { isAdmin, role } = useWhoami()
const events = ref<Event[]>([])
const busy = ref(false)
const session = ref('')
const dir = ref('')
const text = ref('')
const message = ref('')
const feed = ref<HTMLElement>()
let offset = 0
let timer = 0

async function poll() {
  try {
    const s = await getJSON<State>('/api/workspace/pilot?since=' + offset)
    if (s.session !== session.value) { events.value = []; offset = 0; session.value = s.session; return poll() }
    if (s.offset < offset) { events.value = []; offset = 0; return poll() }
    offset = s.offset
    busy.value = s.busy
    dir.value = s.dir
    if (s.events.length) {
      const atEnd = !feed.value || feed.value.scrollHeight - feed.value.scrollTop - feed.value.clientHeight < 80
      events.value.push(...s.events)
      if (atEnd) nextTick(() => { if (feed.value) feed.value.scrollTop = feed.value.scrollHeight })
    }
  } catch (e) { message.value = (e as Error).message }
  timer = window.setTimeout(poll, busy.value ? 1000 : 4000)
}
onMounted(poll)
onUnmounted(() => clearTimeout(timer))

async function send(body: { text?: string; allow?: string[]; kind?: string }) {
  message.value = ''
  try {
    await post('/api/workspace/pilot', body)
    busy.value = true
    clearTimeout(timer); timer = window.setTimeout(poll, 300)
    return true
  } catch (e) { message.value = (e as Error).message; return false }
}
async function submit() {
  const t = text.value.trim()
  if (t && await send({ text: t })) text.value = ''
}
async function stop() {
  try { await post('/api/workspace/pilot/stop') } catch (e) { message.value = (e as Error).message }
}
async function fresh() {
  if (!confirm('Start a new session? The current conversation stays in its log but the agent forgets it.')) return
  const t = text.value.trim() || 'Read HANDOFF.md if it exists and tell me where things stand.'
  if (await send({ text: t, kind: 'new' })) text.value = ''
}
// a denial is answered once: allowing or declining it hides its buttons
const answered = ref(new Set<number>())
function allow(i: number, rules: string[]) { answered.value.add(i); send({ allow: rules }) }
</script>

<template>
  <main v-if="isAdmin()" class="agent">
    <header>
      <b>◎　Agent</b>
      <span class="dim">Claude Code · {{ dir }}</span>
      <span class="state" :class="{on:busy}">{{ busy ? '● working' : '○ idle' }}</span>
      <button v-if="busy" @click="stop">Stop</button>
      <button :disabled="busy" @click="fresh">New session</button>
    </header>
    <div ref="feed" class="feed" aria-live="polite">
      <article>
        <p v-if="!events.length" class="dim">Ask the agent to check the loops, fix the loop, run a benchmark or deploy. It works in the OpenLoop checkout on the VM; anything beyond reading, tests and local git asks you first.</p>
        <template v-for="(e,i) in events" :key="i">
          <div v-if="e.kind==='you'" class="you">{{ e.text }}</div>
          <Markdown v-else-if="e.kind==='text'" :src="e.text"/>
          <code v-else-if="e.kind==='tool'" class="tool">{{ e.text }}</code>
          <details v-else-if="e.kind==='output'" class="output"><summary>output</summary><pre>{{ e.text }}</pre></details>
          <small v-else-if="e.kind==='result'" class="dim">{{ e.text }}</small>
          <div v-else-if="e.kind==='denied'" class="denied">
            <p>Wants to run <code>{{ e.text }}</code></p>
            <template v-if="!answered.has(i) && !busy && i > events.findLastIndex(x => x.kind==='you')">
              <button @click="allow(i, e.allow || [])">Allow {{ e.allow?.join(', ') }}</button>
              <button @click="answered.add(i)">Decline</button>
            </template>
          </div>
          <pre v-else class="error">{{ e.text }}</pre>
        </template>
        <p v-if="busy" class="dim">Working…</p>
      </article>
    </div>
    <footer>
      <p v-if="message" role="status">{{ message }}</p>
      <form @submit.prevent="submit">
        <textarea v-model="text" placeholder="Message the agent…" maxlength="4000" aria-label="Message"
          @keydown.enter.exact="!$event.isComposing && ($event.preventDefault(), submit())"/>
        <button class="send" :disabled="busy || !text.trim()">Send</button>
      </form>
    </footer>
  </main>
  <main v-else-if="role">The agent requires an administrator account.</main>
</template>

<style scoped>
.agent { display:grid; grid-template-rows:auto minmax(0,1fr) auto; height:100%; background:#141619; color:#e7e8eb; --line:#2b3035; --dim:#9ca5ae; --accent:#80dfc5 }
header { display:flex; gap:14px; align-items:center; padding:12px 20px; border-bottom:1px solid var(--line) }
header b { color:var(--accent) }
.state { margin-left:auto; color:var(--dim) }
.state.on { color:var(--accent) }
button { color:inherit; background:#272c31; border:1px solid #394047; font:inherit; padding:6px 12px; border-radius:8px; cursor:pointer }
button:disabled { opacity:.5; cursor:default }
.dim { color:var(--dim) }
.feed { overflow:auto }
article, footer { width:min(94%,860px); margin:auto; overflow-wrap:anywhere }
article { padding:24px 0; font-size:15px; line-height:1.6 }
.you { background:#22272c; border-radius:10px; padding:10px 14px; margin:18px 0 8px; white-space:pre-wrap }
.tool { display:block; color:#c9d1d9; background:#0e1012; padding:6px 10px; border-radius:6px; margin:6px 0; white-space:pre-wrap; font-size:13px }
.output summary { color:var(--dim); cursor:pointer; font-size:12px }
pre { white-space:pre-wrap; font-size:12px; background:#0e1012; padding:8px 10px; border-radius:6px; max-height:360px; overflow:auto }
.error { color:#ff9b8e }
.denied { border:1px solid #6b5a2a; background:#221e12; border-radius:8px; padding:8px 12px; margin:8px 0 }
.denied p { margin:0 0 8px }
.denied button { margin-right:8px }
footer { padding:12px 0 18px }
form { display:flex; gap:10px; align-items:flex-end }
textarea { flex:1; min-height:64px; resize:vertical; background:#1b1f23; color:inherit; border:1px solid var(--line); border-radius:10px; padding:10px; font:inherit }
.send { background:var(--accent); color:#0d1512; border:none }
</style>
