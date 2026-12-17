<script setup lang="ts">
// The chat: continuing agent sessions on the VM (pilot.go), the workspace's or one project's. Claude Code runs with
// tools in auto mode; a project can also use its local model through opencode. Codex stays a one-shot advisor whose
// threads live in this tab. A turn keeps running when the page closes; the page polls the session's log.
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { getJSON, post, projectPath } from '../api'
import ChatAllowance from './ChatAllowance.vue'
import Markdown from './Markdown.vue'

const { name } = defineProps<{ name: string }>()
type Event = { kind: 'you'|'text'|'tool'|'output'|'result'|'denied'|'error'|'model'|'usage'; text: string; allow?: string[]; ctx?: number; out?: number; window?: number }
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
const model = ref('')   // the CLI's own model, from its init line
const ctx = ref(0)      // prompt tokens in context
const outTok = ref(0)   // output tokens of the latest message or turn
const ctxAt = ref(0)    // when the last usage arrived
const now = ref(Date.now())
let busySince = 0, nowTimer = 0
const calm = !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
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
// Typewriter: reveal the newest text event the way a TUI prints it.
const typed = ref(-1), typedLen = ref(0)
let raf = 0
function typeText(i: number, len: number) {
  cancelAnimationFrame(raf)
  if (calm) return
  typed.value = i; typedLen.value = 0
  const dur = Math.min(1500, Math.max(250, len * 2)), t0 = performance.now()
  const step = (t: number) => {
    const f = Math.min(1, (t - t0) / dur)
    typedLen.value = Math.ceil(len * f)
    if (f < 1) raf = requestAnimationFrame(step)
    else typed.value = -1
  }
  raf = requestAnimationFrame(step)
}
const reported = ref(0) // the window the CLI reports at a turn's end; until then a guess from the model's name
const win = computed(() => reported.value || (/1m/.test(model.value) ? 1000000 : 200000))
const pct = computed(() => Math.min(100, Math.round(ctx.value / win.value * 100)))
const ago = computed(() => { const s = Math.max(0, Math.round((now.value - ctxAt.value) / 1000)); return s < 60 ? s + 's ago' : s < 3600 ? Math.floor(s / 60) + 'm ago' : Math.floor(s / 3600) + 'h ago' })
const elapsed = computed(() => Math.max(0, Math.round((now.value - busySince) / 1000)))
const verbs = ['Thinking', 'Reading', 'Running commands', 'Writing']
const verb = computed(() => verbs[Math.floor(elapsed.value / 3) % verbs.length])
const k = (n: number) => n >= 1e6 ? String(Math.round(n / 1e5) / 10).replace(/\.0$/, '') + 'M' : n >= 1000 ? String(Math.round(n / 100) / 10).replace(/\.0$/, '') + 'k' : String(n)
watch(busy, b => {
  clearInterval(nowTimer)
  if (b) { busySince = Date.now(); nowTimer = window.setInterval(() => now.value = Date.now(), 1000) }
  else now.value = Date.now()
})
async function poll() {
  clearTimeout(timer)
  const s = current.value
  if (!s || s.codex) return
  try {
    const st = await getJSON<{ busy: boolean; events: Event[]; offset: number }>(`/api/workspace/pilot?session=${s.id}&since=${offset}`)
    if (current.value?.id !== s.id) return
    if (st.offset < offset) { events.value = []; offset = 0; return poll() }
    offset = st.offset
    now.value = Date.now()
    if (busy.value && !st.busy) usage.value++
    busy.value = st.busy
    if (st.events.length) { take(st.events); scrollEnd() }
  } catch (e) { message.value = (e as Error).message }
  timer = window.setTimeout(poll, busy.value ? 1000 : 5000)
}
// take appends polled events: model and token usage feed the footer meter, and the newest text gets typed out.
function take(evs: Event[]) {
  for (const e of evs) {
    if (e.kind === 'model') model.value = e.text
    if (e.window) reported.value = e.window
    if (e.ctx) { ctx.value = e.ctx; ctxAt.value = Date.now() }
    if (e.out) outTok.value = e.out
  }
  const from = events.value.length
  events.value.push(...evs.filter(e => e.kind !== 'usage')) // usage only feeds the meter
  let lastText = -1
  for (let j = from; j < events.value.length; j++) if (events.value[j].kind === 'text') lastText = j
  if (lastText >= 0) typeText(lastText, events.value[lastText].text.length)
}
function open(s: Session | null) {
  current.value = s
  events.value = s?.codex ? [...(codexThreads.value.find(t => t.id === s.id)?.events || [])] : []
  offset = 0
  busy.value = !!s?.busy
  message.value = ''
  model.value = ''; ctx.value = 0; ctxAt.value = 0; reported.value = 0
  cancelAnimationFrame(raf); typed.value = -1
  if (s) provider.value = s.provider
  scrollEnd(true)
  poll()
}
onMounted(async () => { await loadList(); open(sessions.value[0] || null) })
onUnmounted(() => { clearTimeout(timer); clearTimeout(listTimer); clearInterval(nowTimer); cancelAnimationFrame(raf) })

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
  const i = events.value.findLastIndex(e => e.kind === 'text')
  if (i >= 0) typeText(i, events.value[i].text.length)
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
  if (t === '/clear') { text.value = ''; open(null); return } // like the terminal: a fresh session; the old one stays in the list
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
          <div class="ev">
            <div v-if="e.kind==='you'" class="you">{{ e.text }}</div>
            <template v-else-if="e.kind==='text'">
              <Markdown :src="i===typed ? e.text.slice(0,typedLen) : e.text"/>
              <router-link v-if="/^# Goal\b/im.test(e.text)" class="handoff" :to="{path:'/projects/new',state:{goalDraft:brief(e.text)}}">Use goal in new project →</router-link>
            </template>
            <details v-else-if="e.kind==='tool'" class="toolbox"><summary>{{ e.text.length > 70 ? e.text.slice(0, 70) + '…' : e.text }}</summary><code class="tool">{{ e.text }}</code></details>
            <details v-else-if="e.kind==='output'" class="output"><summary>output</summary><pre>{{ e.text }}</pre></details>
            <small v-else-if="e.kind==='result'" class="dim">{{ e.text === 'done · 0 turns' ? 'done' : e.text }}</small>
            <div v-else-if="e.kind==='denied'" class="denied">
              <p>Wants to run <code>{{ e.text }}</code></p>
              <template v-if="!answered.has(i) && !busy && i > lastYou">
                <button @click="allow(i, e.allow || [])">Allow {{ e.allow?.join(', ') }}</button>
                <button @click="answered.add(i)">Decline</button>
              </template>
            </div>
            <pre v-else-if="e.kind==='error'" class="error">{{ e.text }}</pre>
          </div>
        </template>
        <div v-if="busy" class="thinking" role="status">
          <span class="dots"><i></i><i></i><i></i></span>
          <span>{{ verb }}…</span>
          <span class="dim">{{ elapsed }}s</span>
        </div>
      </article>
    </div>
    <footer>
      <p v-if="message" role="status">{{ message }}</p>
      <div v-if="ctx" class="ctxline">
        <strong>{{ model || current?.provider || provider }}</strong>
        <span>{{ k(ctx) }} / {{ k(win) }} ctx · {{ pct }}%</span>
        <span class="bar"><i :style="{width: pct + '%'}" :class="{hot: pct >= 80}"></i></span>
        <span>+{{ k(outTok) }} out</span>
        <span class="dim">updated {{ ago }}</span>
      </div>
      <ChatAllowance v-if="offer && (current?.provider || provider) !== 'Local'" :provider="current?.provider || provider" :today="0" :max="0" :revision="usage"/>
      <form @submit.prevent="submit">
        <textarea v-model="text" :placeholder="current ? 'Message ' + label(current) + '… (/clear starts fresh' + (current.provider === 'Claude' ? ', /compact shrinks' : '') + ')' : 'Start a chat…'" maxlength="4000" aria-label="Message"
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
.thread span { color:var(--accent); animation:blink 1.2s ease-in-out infinite }
.active, button:hover:not(:disabled) { background:#272c31; color:white }
h2 { margin:26px 10px 8px; font-size:11px; letter-spacing:.1em }
.dim { color:var(--dim) }
.feed { overflow:auto }
article, footer { width:min(94%,860px); margin:auto; overflow-wrap:anywhere }
article { padding:24px 0; font-size:15px; line-height:1.6 }
.welcome { padding-top:clamp(0px,10vh,110px); max-width:560px; margin:auto; animation:rise .5s ease both }
.mark { font-size:42px; color:var(--accent) }
h1 { font-size:clamp(22px,3vw,32px); letter-spacing:-.03em; font-weight:550; margin:10px 0 0 }
.suggest { display:block; width:100%; text-align:left; border-top:1px solid var(--line); border-radius:0; padding:12px 10px }
.suggest span { float:right; color:var(--dim) }
.you { background:#22272c; border-radius:10px; padding:10px 14px; margin:18px 0 8px; white-space:pre-wrap }
.tool { display:block; color:#c9d1d9; background:#0e1012; padding:6px 10px; border-radius:6px; margin:6px 0; white-space:pre-wrap; font-size:13px }
.output summary, .toolbox summary { color:var(--dim); cursor:pointer; font-size:12px }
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
.ev { animation:rise .3s ease both }
@keyframes rise { from { opacity:0; transform:translateY(6px) } }
.thinking { display:flex; align-items:center; gap:8px; color:var(--dim); font-size:13px; margin:14px 0 4px }
.dots { display:inline-flex; gap:3px }
.dots i { width:5px; height:5px; border-radius:50%; background:var(--accent); animation:blink 1.2s ease-in-out infinite }
.dots i:nth-child(2) { animation-delay:.15s }
.dots i:nth-child(3) { animation-delay:.3s }
@keyframes blink { 0%,60%,100% { opacity:.2 } 30% { opacity:1 } }
.ctxline { display:flex; align-items:center; flex-wrap:wrap; gap:4px 10px; font-size:12px; color:var(--dim); margin:6px 0 2px }
.ctxline strong { color:#e7e8eb; font-weight:600 }
.ctxline .bar { flex:0 0 90px; height:4px; background:#262b30 }
.ctxline .bar i.hot { background:var(--warn) }
@media (prefers-reduced-motion: reduce) { .ev, .welcome, .dots i, .thread span { animation:none } }
</style>
