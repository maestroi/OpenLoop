<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { getJSON, post, projectPath } from '../api'
import { useProject } from '../store'
import ChatAllowance from './ChatAllowance.vue'
import ChatTicket from './ChatTicket.vue'
import ProofCard from './ProofCard.vue'
import InspectorText from './InspectorText.vue'
import Markdown from './Markdown.vue'

const { name } = defineProps<{ name: string }>()
const globalChat = !name
const { state, connected, error } = name ? useProject(name) : {state:null,connected:false,error:''}
const endpoint = name ? projectPath(name) : '/api/workspace'
const base = '/p/' + encodeURIComponent(name)
const modes = {
  Project: ['What changed recently?', 'Why is this run stuck?', 'What should I verify next?'],
  Benchmark: ['Compare the recorded runs', 'Where did we lose time?', 'Which results are comparable?'],
  Development: ['Diagnose repeated failures', 'Suggest a regression test', 'Write a coding agent brief'],
}
type Mode = keyof typeof modes
type Reply = { answer:string; model?:{model:string; effort:string}; usage?:{input:number; cached:number; output:number} }
type Turn = Reply & { provider?: string; goal?: boolean; question: string }
type Thread = { mode: Mode; provider: string; turns: Turn[] }
type Settings = { demo?: boolean; token: boolean; codex: boolean; today: number; max: number }
const refreshUsage = ref(0)
const settings = ref<Settings>()
const revision = ref('')
const ladder = ref('')
const providers = computed(() => [
  ...(settings.value?.token ? ['Claude'] : []),
  ...(settings.value?.codex ? ['Codex'] : []),
])
const key = 'operator.v1.' + name
const threads = ref<Thread[]>([])
const index = ref(0)
const current = computed(() => threads.value[index.value])
const text = ref('')
const busy = ref(false)
const message = ref('')
const input = ref<HTMLTextAreaElement>()
const ticket = ref<string | null>(null)
const commands = [
  ['/goal', 'Refine a goal with the local skill'],
  ['/project', 'Plan a new project'],
  ['/ticket', 'Draft a ticket for review'],
  ['/help', 'Show available commands'],
]
const commandsOpen = ref(false)
const matches = computed(() => {
  if (!commandsOpen.value && !/^\/\S*$/.test(text.value)) return []
  return commands.filter(([cmd]) => (commandsOpen.value || cmd.startsWith(text.value))
    && (cmd !== '/ticket' || current.value?.mode !== 'Benchmark'))
})
function insert(cmd: string) {
  const draft = text.value.replace(/^\/\S*\s*/, '')
  commandsOpen.value = cmd === '/help'
  text.value = commandsOpen.value ? draft : cmd + ' ' + draft
  input.value?.focus()
}
function filed(project: string) {
  ticket.value = null
  text.value = ''
  message.value = settings.value?.demo ? 'Demo only. No ticket was filed.' : 'Ticket sent to ' + project
}
function brief(answer: string) {
  return answer.slice(answer.search(/^# Goal\b/im)).split(/^#{1,2} REFERENCES\.md/im)[0].trim().replace(/\n```$/, '')
}

const feed = ref<HTMLElement>()
const inShell = !!document.getElementById('chat-links')
const inspector = ref(false)
const total = computed(() => state?.value ? state.value.done + state.value.open + state.value.blocked : 0)

function save() {
  try { sessionStorage.setItem(key, JSON.stringify(threads.value)) }
  catch { message.value = 'Unable to save this conversation in this tab.' }
}
function select(i: number) {
  ticket.value = null
  commandsOpen.value = false
  index.value = i
  text.value = message.value = ''
  scroll()
}
function start(mode: Mode = 'Project') {
  const provider = providers.value.includes(current.value?.provider) ? current.value.provider : providers.value[0] || ''
  if (current.value && !current.value.turns.length) {
    ticket.value = null
    current.value.mode = mode
    current.value.provider = provider
  } else {
    threads.value.unshift({mode, provider, turns: []})
    select(0)
  }
  save()
}
function remove() {
  threads.value.splice(index.value, 1)
  if (!threads.value.length) start()
  select(0)
  save()
}
function scroll() {
  nextTick(() => { if (feed.value) feed.value.scrollTop = feed.value.scrollHeight })
}
onMounted(async () => {
  try {
    const config = await getJSON<{ operator: Settings; rev: string; ladder: string }>(endpoint + '/settings')
    settings.value = config.operator
    revision.value = config.rev
    ladder.value = config.ladder
    try { threads.value = JSON.parse(sessionStorage.getItem(key) || '[]') } catch { threads.value = [] }
    for (const thread of threads.value) {
      for (const turn of thread.turns) turn.provider ??= thread.provider
    }
    if (!threads.value.length) start()
    scroll()
  } catch { message.value = 'Could not load operator settings. Reload to retry.' }
})
async function send() {
  const thread = current.value
  const question = text.value.trim()
  if (!question || busy.value || !settings.value) return
  commandsOpen.value = false
  const [cmd] = question.split(/\s+/)
  const detail = question.slice(cmd.length).trim()
  if (cmd === '/help' || cmd === '/') { insert('/help'); return }
  if (cmd === '/ticket') {
    if (thread.mode === 'Benchmark') { message.value = 'Benchmark chat is observation only.'; return }
    message.value = ''
    ticket.value = detail
    return
  }
  if (cmd.startsWith('/') && !['/goal','/refine-goal','/project'].includes(cmd)) {
    message.value = 'Unknown command. Type / for available commands.'
    return
  }
  if (!providers.value.includes(thread.provider)) { message.value = 'Select an available provider.'; return }
  const goal = globalChat || cmd.startsWith('/') || !!thread.turns.at(-1)?.goal
  const prompt = cmd.startsWith('/') ? (cmd === '/project' ? 'Help me plan a new project. ' : 'Refine the goal. ') + detail : question
  const recent = thread.turns.slice(-4)
  const history = recent.map((t, i) => [t.question.slice(0,600),
    t.answer.slice(0,goal && i===recent.length-1 ? 6500 : 1600)])
  busy.value = true
  message.value = text.value = ''
  thread.turns.push({question, provider:thread.provider, goal, answer:''})
  scroll()
  try {
    const result = await post<Reply & {today:number}>(endpoint + '/chat', {
      provider:thread.provider, scope:thread.mode, text:prompt, history, kind:goal ? 'goal' : '',
    })
    Object.assign(thread.turns.at(-1)!, { answer: result.answer, model:result.model, usage:result.usage })
    settings.value.today = result.today
    save()
  } catch (e) {
    thread.turns.pop()
    text.value = question
    message.value = (e as Error).message
  } finally { busy.value = false; refreshUsage.value++; scroll() }
}
async function copy(answer:string) {
  try { await navigator.clipboard.writeText(answer); message.value = 'Copied to clipboard.' }
  catch { message.value = 'Select the answer to copy it manually.' }
}
</script>

<template>
  <div class="workspace" :class="{global:globalChat}">
    <Teleport to="#chat-links" :disabled="!inShell">
      <button :disabled="busy" class="new chat-new" @click="start()">＋　New chat</button>
      <h2>Chats in this tab</h2>
      <button class="thread" v-for="(t,i) in threads" :key="i" :disabled="busy" :class="{active:i===index}" @click="select(i)">{{ t.turns[0]?.question || 'New chat' }}</button>
    </Teleport>
    <section>
      <Teleport to="#chat-actions" :disabled="!inShell">
        <button v-if="name" class="inspect" @click="inspector=!inspector">Run</button>
        <button v-if="current?.turns.length" :disabled="busy" @click="remove">Delete chat</button>
      </Teleport>
      <div ref="feed" class="feed" aria-live="polite">
        <article v-if="current">
          <div v-if="!current.turns.length" class="welcome">
            <div class="mark">◎</div>
            <template v-if="globalChat">
              <h1>What do you want to build?</h1>
              <p>Start with an idea. Refine the goal here, then review it in project setup.</p>
              <button v-for="([cmd,label]) in commands.slice(0,3)" :key="cmd" class="suggest" @click="insert(cmd)"><b>{{ cmd }}</b>　{{ label }} <span>↘</span></button>
            </template>
            <template v-else>
            <h1>What should we investigate?</h1>
            <p>Ask about {{ name }} without interrupting the worker.</p>
            <div class="modes">
              <button v-for="(_,m) in modes" :key="m" :class="{active:m===current.mode}" @click="start(m)">{{ m }}</button>
            </div>
            <button v-for="question in modes[current.mode]" :key="question" class="suggest" @click="text=question">{{ question }} <span>↘</span></button>
            </template>
          </div>
          <template v-for="(turn,i) in current.turns" :key="i">
            <div class="question">{{ turn.question }}</div>
            <b>◎　{{ turn.provider }} · {{ globalChat ? 'Workspace' : current.mode }}</b>
            <Markdown v-if="turn.answer" :src="turn.answer"/>
            <p v-else>Thinking…</p>
            <small v-if="turn.usage">{{ turn.model?.model || turn.provider }} · {{ turn.usage.input.toLocaleString() }} input ({{ turn.usage.cached.toLocaleString() }} cached) · {{ turn.usage.output.toLocaleString() }} output tokens</small>
            <button v-if="turn.answer" @click="copy(turn.answer)">Copy answer</button>
            <router-link v-if="turn.answer && turn.goal && /^# Goal\b/im.test(turn.answer)" class="handoff" :to="{path:'/projects/new',state:{goalDraft:brief(turn.answer)}}">Use goal in new project →</router-link>
            <button v-if="turn.answer && current.mode!=='Benchmark' && !busy && ticket===null" @click="ticket=turn.answer">Draft ticket</button>
          </template>
        </article>
      </div>
      <footer>
        <p v-if="message" role="status">{{ message }}</p>
        <template v-if="settings && current">
          <p v-if="!providers.includes(current.provider)">Choose an available provider or check the service account login.</p>
          <ChatAllowance v-show="ticket===null" :provider="current.provider" :today="settings.today" :max="settings.max" :revision="refreshUsage"/>
          <ChatTicket v-if="ticket!==null" :name="name" :draft="ticket" @close="ticket=null" @sent="filed"/>
          <form v-else @submit.prevent="send">
            <div v-if="matches.length" class="commands">
              <button v-for="[cmd,label] in matches" :key="cmd" type="button" @click="insert(cmd)"><b>{{ cmd }}</b>{{ label }}</button>
            </div>
            <textarea ref="input" v-model="text" @input="commandsOpen=false" @keydown.esc="commandsOpen=false" aria-label="Question" placeholder="Ask a question or type / for commands…" maxlength="4000" :disabled="busy" @keydown.enter.exact="!$event.isComposing && ($event.preventDefault(),send())"/>
            <div class="tools">
              <button type="button" class="slash" :disabled="busy" aria-label="Commands" @click="commandsOpen=!commandsOpen; input?.focus()">/</button>
              <div class="provider" role="group" aria-label="Provider">
                <button v-for="p in ['Claude','Codex']" :key="p" type="button"
                  :aria-pressed="current.provider===p" :disabled="busy || !providers.includes(p)"
                  :title="providers.includes(p) ? 'Use '+p+' for the next message' : p+' unavailable on the service account'"
                  @click="current.provider=p; save()">{{ p }}</button>
              </div>
              <span>{{ globalChat ? 'Workspace' : current.mode }}</span>
              <button class="send" :disabled="busy || !text.trim()" aria-label="Send"><svg width="20" height="20" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10 17V3m-6 6 6-6 6 6"/></svg></button>
            </div>
          </form>
          <small v-if="providers.length===1 && ticket===null">{{ providers[0]==='Claude' ? 'Codex' : 'Claude' }} unavailable. Check the service account login in Settings.</small>
          <small v-if="ticket===null">{{ current.mode === 'Benchmark' ? 'Includes service-wide Sokoban results. ' : '' }}Sends {{ globalChat ? 'your message' : 'project evidence' }} and up to four recent exchanges to {{ current.provider || 'the selected provider' }}. No worker instructions.</small>
        </template>
      </footer>
    </section>
    <aside v-if="name" class="right" :class="{visible:inspector}">
      <button class="inspect" @click="inspector=false">Close</button>
      <h2>Run inspector</h2>
      <p v-if="error">{{ error }}</p>
      <template v-if="state">
        <b>●　{{ state.state }}</b> · {{ state.uptime }}
        <progress :max="total || 1" :value="state.done"/>
        {{ state.done }} of {{ total }} done · {{ state.blocked }} blocked
        <h2>Current task</h2>
        <template v-if="state.now">
          <strong>{{ state.now.role }}</strong>
          <InspectorText :key="state.now.increment" :text="state.now.increment" />
          <p>{{ state.now.model }} · {{ state.now.tools }} tools</p>
        </template>
        <p v-else>No active session</p>
        <ProofCard :name="name" :proof="state.proof" />
        <router-link class="shortcut" :to="base+'/overview'">Run details &amp; metrics</router-link>
        <h2>Configuration</h2>
        <small>Model ladder</small>
        <div>{{ ladder || state.ladder || 'Default' }}</div>
        <small>OpenLoop {{ revision }}</small>
        <router-link class="shortcut" :to="base+'/files'">Project files</router-link>
        <router-link class="shortcut" :to="base+'/settings'">Settings &amp; controls</router-link>
        <h2>Recent activity</h2>
        <div v-for="(event,i) in state.timeline?.slice(0,5)" :key="i" class="event">
          <small>{{ event.time }}</small>
          <InspectorText :key="event.time + event.text" :text="event.text" />
        </div>
        <small>{{ settings?.demo ? 'Sample run' : connected ? 'Live updates' : 'Reconnecting…' }}</small>
      </template>
    </aside>
  </div>
</template>
<style scoped src="./operator-chat.css"></style>
