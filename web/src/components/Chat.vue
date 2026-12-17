<script setup lang="ts">
// The chat: continuing agent sessions on the VM (pilot.go), the workspace's or one project's. Claude Code runs with
// tools in auto mode; a project can also use its local model through opencode. Codex stays a one-shot advisor whose
// threads live in this tab. A turn keeps running when the page closes; the page polls the session's log.
import { computed, nextTick, onMounted, onUnmounted, ref } from 'vue'
import { getJSON, post, projectPath } from '../api'
import ChatAllowance from './ChatAllowance.vue'
import Markdown from './Markdown.vue'

const { name } = defineProps<{ name: string }>()
type Event = { kind: 'you'|'text'|'tool'|'output'|'result'|'denied'|'error'; text: string; allow?: string[] }
type Session = { id: string; provider: string; model?: string; title: string; busy: boolean; codex?: boolean }
type List = { sessions: Session[]; claude: boolean; codex: boolean; local: string }
const scope = name || '.workspace'
const inShell = !!document.getElementById('chat-links')
const sessions = ref<Session[]>([])
const offer = ref<List>()
const current = ref<Session | null>(null) // null: a new chat
const provider = ref('Claude')
const events = ref<Event[]>([])
const busy = ref(false)
const text = ref('')
const message = ref('')
const feed = ref<HTMLElement>()
const usage = ref(0)
let offset = 0, timer = 0, listTimer = 0

// Codex threads: one-shot answers through the older chat endpoint, kept in this tab
const codexKey = 'codex.v1.' + scope
const codexThreads = ref<{ id: string; title: string; events: Event[] }[]>(JSON.parse(sessionStorage.getItem(codexKey) || '[]'))
const saveCodex = () => sessionStorage.setItem(codexKey, JSON.stringify(codexThreads.value))
const allSessions = computed<Session[]>(() => [...sessions.value,
  ...codexThreads.value.map(t => ({ id: t.id, provider: 'Codex', title: t.title, busy: false, codex: true }))])

async function loadList() {
  try {
    const l = await getJSON<List>('/api/workspace/pilot?scope=' + encodeURIComponent(scope))
    offer.value = l
    sessions.value = l.sessions || []
    if (!l.claude && provider.value === 'Claude') provider.value = l.local ? 'Local' : l.codex ? 'Codex' : 'Claude'
  } catch (e) { message.value = (e as Error).message }
  clearTimeout(listTimer); listTimer = window.setTimeout(loadList, 8000)
}
function scrollEnd(force = false) {
  const f = feed.value
  if (force || !f || f.scrollHeight - f.scrollTop - f.clientHeight < 120) nextTick(() => { if (feed.value) feed.value.scrollTop = feed.value.scrollHeight })
}
async function poll() {
  clearTimeout(timer)
  const s = current.value
  if (!s || s.codex) return
  try {
    const st = await getJSON<{ busy: boolean; events: Event[]; offset: number }>(`/api/workspace/pilot?session=${s.id}&since=${offset}`)
    if (current.value?.id !== s.id) return
    if (st.offset < offset) { events.value = []; offset = 0; return poll() }
    offset = st.offset
    if (busy.value && !st.busy) usage.value++
    busy.value = st.busy
    if (st.events.length) { events.value.push(...st.events); scrollEnd() }
  } catch (e) { message.value = (e as Error).message }
  timer = window.setTimeout(poll, busy.value ? 1000 : 5000)
}
function open(s: Session | null) {
  current.value = s
  events.value = s?.codex ? [...(codexThreads.value.find(t => t.id === s.id)?.events || [])] : []
  offset = 0
  busy.value = !!s?.busy
  message.value = ''
  if (s) provider.value = s.provider
  scrollEnd(true)
  poll()
}
onMounted(async () => { await loadList(); open(sessions.value[0] || null) })
onUnmounted(() => { clearTimeout(timer); clearTimeout(listTimer) })

async function codexAsk(question: string) {
  let t = codexThreads.value.find(x => x.id === current.value?.id)
  if (!t) {
    t = { id: 'codex-' + Date.now(), title: question.slice(0, 80), events: [] }
    codexThreads.value.unshift(t)
    current.value = { id: t.id, provider: 'Codex', title: t.title, busy: false, codex: true }
  }
  const pairs: [string, string][] = []
  for (let i = 0; i < t.events.length - 1; i++) if (t.events[i].kind === 'you') pairs.push([t.events[i].text.slice(0, 600), (t.events[i + 1]?.text || '').slice(0, 1600)])
  t.events.push({ kind: 'you', text: question })
  events.value = [...t.events]
  busy.value = true
  try {
    const r = await post<{ answer: string }>((name ? projectPath(name) : '/api/workspace') + '/chat',
      { provider: 'Codex', scope: name ? 'Project' : '', text: question, history: pairs.slice(-4) })
    t.events.push({ kind: 'text', text: r.answer })
  } catch (e) { t.events.push({ kind: 'error', text: (e as Error).message }) }
  busy.value = false
  events.value = [...t.events]
  saveCodex(); usage.value++; scrollEnd(true)
}
async function send(body: { text?: string; allow?: string[] }) {
  message.value = ''
  if (current.value?.codex || (!current.value && provider.value === 'Codex')) { if (body.text) await codexAsk(body.text); return true }
  try {
    const r = await post<{ session: string }>('/api/workspace/pilot', current.value
      ? { id: current.value.id, ...body }
      : { name, provider: provider.value, ...body })
    if (!current.value) {
      await loadList()
      current.value = sessions.value.find(s => s.id === r.session) || { id: r.session, provider: provider.value, title: body.text || '', busy: true }
      offset = 0; events.value = []
    }
    busy.value = true
    timer = window.setTimeout(poll, 300)
    return true
  } catch (e) { message.value = (e as Error).message; return false }
}
async function submit() {
  const t = text.value.trim()
  if (t && !busy.value && await send({ text: t })) text.value = ''
}
async function stop() {
  if (current.value) try { await post('/api/workspace/pilot/stop', { id: current.value.id }) } catch (e) { message.value = (e as Error).message }
}
async function remove() {
  const s = current.value
  if (!s || !confirm('Remove "' + s.title + '" from the list?')) return
  if (s.codex) { codexThreads.value = codexThreads.value.filter(t => t.id !== s.id); saveCodex() }
  else try { await post('/api/workspace/pilot/delete', { id: s.id }); await loadList() } catch (e) { message.value = (e as Error).message; return }
  open(sessions.value[0] || null)
}
const answered = ref(new Set<number>())
function allow(i: number, rules: string[]) { answered.value.add(i); send({ allow: rules }) }
const lastYou = computed(() => events.value.findLastIndex(e => e.kind === 'you'))
function brief(answer: string) {
  return answer.slice(answer.search(/^# Goal\b/im)).split(/^#{1,2} REFERENCES\.md/im)[0].trim().replace(/\n```$/, '')
}
const label = (s: Session) => s.provider === 'Local' ? 'Local · ' + (s.model || offer.value?.local) : s.provider
const suggestions = name
  ? ['Why is this run stuck?', 'What changed recently?', 'What should I verify next?']
  : ['How are the loops doing?', 'Refine a goal for a new project', 'Compare the benchmark runs']
</script>

<template>
  <div class="chat">
    <Teleport to="#chat-links" :disabled="!inShell">
      <button class="new chat-new" :class="{active:!current}" @click="open(null)">＋　New chat</button>
      <h2>Chats</h2>
      <button v-for="s in allSessions" :key="s.id" class="thread" :class="{active:current?.id===s.id}" :title="label(s)" @click="open(s)">
        <span v-if="s.busy">● </span>{{ s.title || 'Untitled' }}<small> · {{ s.provider }}</small>
      </button>
    </Teleport>
    <Teleport to="#chat-actions" :disabled="!inShell">
      <button v-if="busy && current && !current.codex" @click="stop">Stop</button>
      <button v-if="current" :disabled="busy" @click="remove">Delete chat</button>
    </Teleport>
    <div ref="feed" class="feed" aria-live="polite">
      <article>
        <div v-if="!current" class="welcome">
          <div class="mark">◎</div>
          <h1>{{ name ? 'What should we look at in ' + name + '?' : 'What are we working on?' }}</h1>
          <p>A continuing session with tools on the VM{{ name ? ', focused on this project' : '' }}. Anything risky asks you first.</p>
          <button v-for="q in suggestions" :key="q" class="suggest" @click="text=q">{{ q }} <span>↘</span></button>
        </div>
        <template v-for="(e,i) in events" :key="i">
          <div v-if="e.kind==='you'" class="you">{{ e.text }}</div>
          <template v-else-if="e.kind==='text'">
            <Markdown :src="e.text"/>
            <router-link v-if="/^# Goal\b/im.test(e.text)" class="handoff" :to="{path:'/projects/new',state:{goalDraft:brief(e.text)}}">Use goal in new project →</router-link>
          </template>
          <code v-else-if="e.kind==='tool'" class="tool">{{ e.text }}</code>
          <details v-else-if="e.kind==='output'" class="output"><summary>output</summary><pre>{{ e.text }}</pre></details>
          <small v-else-if="e.kind==='result'" class="dim">{{ e.text === 'done · 0 turns' ? 'done' : e.text }}</small>
          <div v-else-if="e.kind==='denied'" class="denied">
            <p>Wants to run <code>{{ e.text }}</code></p>
            <template v-if="!answered.has(i) && !busy && i > lastYou">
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
      <ChatAllowance v-if="offer && (current?.provider || provider) !== 'Local'" :provider="current?.provider || provider" :today="0" :max="0" :revision="usage"/>
      <form @submit.prevent="submit">
        <textarea v-model="text" :placeholder="current ? 'Message ' + label(current) + '…' : 'Start a chat…'" maxlength="4000" aria-label="Message"
          @keydown.enter.exact="!$event.isComposing && ($event.preventDefault(), submit())"/>
        <div class="tools">
          <div v-if="!current && offer" class="provider" role="group" aria-label="Model">
            <button type="button" :aria-pressed="provider==='Claude'" :disabled="!offer.claude" @click="provider='Claude'">Claude</button>
            <button v-if="offer.local" type="button" :aria-pressed="provider==='Local'" @click="provider='Local'">Local · {{ offer.local }}</button>
            <button v-if="offer.codex" type="button" :aria-pressed="provider==='Codex'" @click="provider='Codex'">Codex</button>
          </div>
          <span v-else-if="current" class="dim">{{ label(current) }}</span>
          <button class="send" :disabled="busy || !text.trim()">Send</button>
        </div>
      </form>
    </footer>
  </div>
</template>

<style scoped>
.chat { display:grid; grid-template-rows:minmax(0,1fr) auto; height:100%; background:#141619; color:#e7e8eb; --line:#2b3035; --dim:#9ca5ae; --accent:#80dfc5 }
button { color:inherit; background:none; border:none; font:inherit; padding:8px 12px; border-radius:8px; cursor:pointer }
button:disabled { opacity:.5; cursor:default }
.new, .thread { display:block; width:100%; text-align:left; overflow:hidden; text-overflow:ellipsis; white-space:nowrap }
.new { border:1px solid #394047; color:white }
.thread small { color:var(--dim) }
.thread span { color:var(--accent) }
.active, button:hover:not(:disabled) { background:#272c31; color:white }
h2 { margin:26px 10px 8px; font-size:11px; letter-spacing:.1em }
.dim { color:var(--dim) }
.feed { overflow:auto }
article, footer { width:min(94%,860px); margin:auto; overflow-wrap:anywhere }
article { padding:24px 0; font-size:15px; line-height:1.6 }
.welcome { padding-top:clamp(0px,10vh,110px); max-width:560px; margin:auto }
.mark { font-size:42px; color:var(--accent) }
h1 { font-size:clamp(22px,3vw,32px); letter-spacing:-.03em; font-weight:550; margin:10px 0 0 }
.suggest { display:block; width:100%; text-align:left; border-top:1px solid var(--line); border-radius:0; padding:12px 10px }
.suggest span { float:right; color:var(--dim) }
.you { background:#22272c; border-radius:10px; padding:10px 14px; margin:18px 0 8px; white-space:pre-wrap }
.tool { display:block; color:#c9d1d9; background:#0e1012; padding:6px 10px; border-radius:6px; margin:6px 0; white-space:pre-wrap; font-size:13px }
.output summary { color:var(--dim); cursor:pointer; font-size:12px }
pre { white-space:pre-wrap; font-size:12px; background:#0e1012; padding:8px 10px; border-radius:6px; max-height:360px; overflow:auto }
.error { color:#ff9b8e }
.denied { border:1px solid #6b5a2a; background:#221e12; border-radius:8px; padding:8px 12px; margin:8px 0 }
.denied p { margin:0 0 8px }
.denied button { background:#272c31; border:1px solid #394047; margin-right:8px }
.handoff { display:inline-block; color:var(--accent); margin:6px 0 }
footer { padding:10px 0 18px }
textarea { width:100%; box-sizing:border-box; min-height:70px; resize:vertical; background:#1b1f23; color:inherit; border:1px solid var(--line); border-radius:10px; padding:10px; font:inherit }
.tools { display:flex; gap:10px; align-items:center; margin-top:8px }
.provider { display:flex; gap:4px }
.provider [aria-pressed=true] { background:#272c31; color:var(--accent) }
.send { margin-left:auto; background:var(--accent); color:#0d1512 }
</style>
