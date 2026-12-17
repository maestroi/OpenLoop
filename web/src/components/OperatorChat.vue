<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { getJSON, post, projectPath } from '../api'
import { useProject } from '../store'
import ProofCard from './ProofCard.vue'
import Markdown from './Markdown.vue'

const { name } = defineProps<{ name: string }>()
const { state, connected, error } = useProject(name)
const base = '/p/' + encodeURIComponent(name)
const modes = {
  Project: ['What changed recently?', 'Why is this run stuck?', 'What should I verify next?'],
  Benchmark: ['Compare the recorded runs', 'Where did we lose time?', 'Which results are comparable?'],
  Development: ['Diagnose repeated failures', 'Suggest a regression test', 'Write a coding agent brief'],
}
type Mode = keyof typeof modes
type Turn = { question: string; answer: string }
type Thread = { mode: Mode; provider: string; turns: Turn[] }
type Settings = { demo?: boolean; token: boolean; codex: boolean; today: number; max: number }
const settings = ref<Settings>()
const revision = ref('')
const ladder = ref('')
const providers = computed(() => [
  ...(settings.value?.codex ? ['Codex'] : []),
  ...(settings.value?.token ? ['Claude'] : []),
])
const key = 'operator.v1.' + name
const threads = ref<Thread[]>([])
const index = ref(0)
const current = computed(() => threads.value[index.value])
const text = ref('')
const busy = ref(false)
const message = ref('')
const feed = ref<HTMLElement>()
const drawer = ref(false)
const inspector = ref(false)
const total = computed(() => state.value ? state.value.done + state.value.open + state.value.blocked : 0)

function save() {
  try { sessionStorage.setItem(key, JSON.stringify(threads.value)) }
  catch { message.value = 'Unable to save this conversation in this tab.' }
}
function select(i: number) {
  index.value = i
  text.value = message.value = ''
  drawer.value = false
  scroll()
}
function start(mode: Mode = 'Project') {
  const provider = providers.value.includes(current.value?.provider) ? current.value.provider : providers.value[0] || ''
  if (current.value && !current.value.turns.length) {
    current.value.mode = mode
    current.value.provider = provider
    drawer.value = false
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
    const config = await getJSON<{ operator: Settings; rev: string; ladder: string }>(projectPath(name, '/settings'))
    settings.value = config.operator
    revision.value = config.rev
    ladder.value = config.ladder
    try { threads.value = JSON.parse(sessionStorage.getItem(key) || '[]') } catch { threads.value = [] }
    if (!threads.value.length) start()
    scroll()
  } catch { message.value = 'Could not load operator settings. Reload to retry.' }
})
async function send() {
  const thread = current.value
  const question = text.value.trim()
  if (!question || busy.value || !settings.value || !providers.value.includes(thread.provider)) return
  const history = thread.turns.slice(-4).map(t => [t.question.slice(0,600), t.answer.slice(0,1600)])
  busy.value = true
  message.value = text.value = ''
  thread.turns.push({question, answer:''})
  scroll()
  try {
    const result = await post<{answer:string; today:number}>(projectPath(name, '/chat'), {
      provider:thread.provider, scope:thread.mode, text:question, history,
    })
    thread.turns.at(-1)!.answer = result.answer
    settings.value.today = result.today
    save()
  } catch (e) {
    thread.turns.pop()
    text.value = question
    message.value = (e as Error).message
  } finally { busy.value = false; scroll() }
}
async function copy(answer:string) {
  try { await navigator.clipboard.writeText(answer); message.value = 'Copied to clipboard.' }
  catch { message.value = 'Select the answer to copy it manually.' }
}
</script>

<template>
  <div class="workspace">
    <aside :class="{visible:drawer}">
      <router-link class="wordmark" to="/projects"><span>◎</span> OpenLoop</router-link>
      <router-link class="new create" to="/projects#new">＋　New project</router-link>
      <router-link to="/projects">All projects</router-link>
      <h2>{{ name }}</h2>
      <router-link v-for="page in ['overview','proof','plan','logs','files','settings']" :key="page" :to="base+'/'+page">{{ page }}</router-link>
      <router-link v-if="!settings?.demo" :to="base+'/operator/legacy'">Claude inbox tools</router-link>
      <button :disabled="busy" class="new chat-new" @click="start()">＋　New chat</button>
      <h2>Chats in this tab</h2>
      <button v-for="(t,i) in threads" :key="i" :disabled="busy" :class="{active:i===index}" @click="select(i)">{{ t.turns[0]?.question || 'New chat' }}</button>
      <button class="mobile" @click="drawer=false">Close</button>
    </aside>
    <section>
      <header>
        <button class="mobile" @click="drawer=!drawer">☰</button>
        <strong>{{ name }}</strong>
        <span>{{ settings?.demo ? 'Sample data · simulated replies' : 'Read only' }}</span>
        <button class="inspect" @click="inspector=!inspector">Run</button>
        <button v-if="current?.turns.length" :disabled="busy" @click="remove">Delete chat</button>
      </header>
      <div ref="feed" class="feed" aria-live="polite">
        <article v-if="current">
          <div v-if="!current.turns.length" class="welcome">
            <div class="mark">◎</div>
            <h1>What should we investigate?</h1>
            <p>Ask about {{ name }} without interrupting the worker.</p>
            <div class="modes">
              <button v-for="(_,m) in modes" :key="m" :class="{active:m===current.mode}" @click="start(m)">{{ m }}</button>
            </div>
            <button v-for="question in modes[current.mode]" :key="question" class="suggest" @click="text=question">{{ question }} <span>↘</span></button>
          </div>
          <template v-for="(turn,i) in current.turns" :key="i">
            <div class="question">{{ turn.question }}</div>
            <b>◎　{{ current.provider }} · {{ current.mode }}</b>
            <Markdown v-if="turn.answer" :src="turn.answer"/>
            <p v-else>Reviewing project evidence…</p>
            <button v-if="turn.answer" @click="copy(turn.answer)">Copy answer</button>
          </template>
        </article>
      </div>
      <footer>
        <p v-if="message" role="status">{{ message }}</p>
        <template v-if="settings && current">
          <p v-if="!providers.includes(current.provider)">Provider unavailable. Check the service account login and start a new chat.</p>
          <form @submit.prevent="send">
            <textarea v-model="text" aria-label="Question" placeholder="Ask about this run…" maxlength="4000" :disabled="busy" @keydown.enter.exact="!$event.isComposing && ($event.preventDefault(),send())"/>
            <div class="tools">
              <select v-model="current.provider" aria-label="Provider" :disabled="!!current.turns.length" @change="save">
                <option v-for="p in providers" :key="p">{{ p }}</option>
              </select>
              <span>{{ current.mode }} · {{ settings.today }}/{{ settings.max }} today</span>
              <button :disabled="busy || !text.trim() || !providers.includes(current.provider)" aria-label="Send">↑</button>
            </div>
          </form>
          <small>{{ current.mode === 'Benchmark' ? 'Includes service-wide Sokoban results. ' : '' }}Sends project evidence and up to four recent exchanges to {{ current.provider || 'the selected provider' }}. No worker instructions.</small>
        </template>
      </footer>
    </section>
    <aside class="right" :class="{visible:inspector}">
      <button class="inspect" @click="inspector=false">Close</button>
      <h2>Run inspector</h2>
      <p v-if="error">{{ error }}</p>
      <template v-if="state">
        <b>●　{{ state.state }}</b> · {{ state.uptime }}
        <progress :max="total || 1" :value="state.done"/>
        {{ state.done }} of {{ total }} done · {{ state.blocked }} blocked
        <h2>Current task</h2>
        <template v-if="state.now">
          <strong>{{ state.now.increment }} · {{ state.now.role }}</strong>
          <p>{{ state.now.model }} · {{ state.now.tools }} tools</p>
        </template>
        <p v-else>No active session</p>
        <ProofCard :name="name" :proof="state.proof" />
        <router-link class="shortcut" :to="base+'/overview'">Run details &amp; metrics ↗</router-link>
        <h2>Configuration</h2>
        <small>Model ladder</small>
        <div>{{ ladder || state.ladder || 'Default' }}</div>
        <small>OpenLoop {{ revision }}</small>
        <router-link class="shortcut" :to="base+'/files'">Project files ↗</router-link>
        <router-link class="shortcut" :to="base+'/settings'">Settings &amp; controls ↗</router-link>
        <h2>Recent activity</h2>
        <div v-for="(event,i) in state.timeline?.slice(0,5)" :key="i" class="event"><small>{{ event.time }}</small>{{ event.text }}</div>
        <small>{{ settings?.demo ? 'Sample run' : connected ? 'Live updates' : 'Reconnecting…' }}</small>
      </template>
    </aside>
  </div>
</template>
<style scoped src="./operator-chat.css"></style>
