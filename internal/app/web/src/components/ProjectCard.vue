<script setup lang="ts">
import { milestoneShare } from '../format'
import { computed, ref } from 'vue'
import { post, postRaw, projectPath } from '../api'
import { copyText } from '../clipboard'
import { useWhoami } from '../whoami'
import RungSelect from './RungSelect.vue'

export interface ProjectRow {
  name: string; state: string; done: number; open: number; blocked: number; now: string
  milestones?: { id: string; state: string }[]; light?: string
  provider?: string; ladder?: string; remote?: string; keysUrl?: string; pubKey?: string; assets?: string[]
}
const props = defineProps<{ p: ProjectRow; models: string[] }>()
const emit = defineEmits<{ changed: []; message: [text: string, bad: boolean] }>()
const { isAdmin } = useWhoami()
const total = computed(() => props.p.done + props.p.open + props.p.blocked)
const pct = (n: number) => (total.value ? (100 * n) / total.value : 0)
const ms = computed(() => milestoneShare(props.p.milestones))
const rungs = ref([...(props.p.ladder ?? '').split(',').map((s) => s.trim()), '', '', ''].slice(0, 3))
const file = ref<HTMLInputElement | null>(null)
const nowOpen = ref(false)
const menu = ref(false)
const active = computed(() => props.p.state === 'running' || props.p.state === 'waiting') // waiting for its model: the loop is up

async function act(action: 'connect' | 'start' | 'stop' | 'archive') {
  if (action === 'archive' && !confirm(`Archive ${props.p.name}? It leaves this list; its repo and files are kept.`)) return
  if (action === 'stop' && !confirm(`Stop ${props.p.name}?`)) return
  menu.value = false
  try { emit('message', (await post<{ message?: string }>(projectPath(props.p.name, `/${action}`))).message ?? 'ok', false); emit('changed') } catch (e: any) { emit('message', String(e.message ?? e), true) }
}
async function saveLadder() {
  try { emit('message', (await post<{ message?: string }>(projectPath(props.p.name, '/ladder'), { ladder: rungs.value.filter((r) => r.trim()).join(',') })).message ?? 'saved', false); emit('changed') } catch (e: any) { emit('message', String(e.message ?? e), true) }
}
async function upload() {
  const f = file.value?.files?.[0]
  if (!f) return emit('message', 'Choose a file first', true)
  try { emit('message', (await postRaw<{ message?: string }>(projectPath(props.p.name, `/assets?file=${encodeURIComponent(f.name)}`), f)).message ?? 'uploaded', false); emit('changed') } catch (e: any) { emit('message', String(e.message ?? e), true) }
}
</script>

<template>
  <article class="pcard card">
    <div class="phead">
      <router-link :to="`/p/${encodeURIComponent(p.name)}/overview`" class="pname">{{ p.name }}</router-link>
      <span class="pill state-pill" :class="p.state">{{ p.state }}</span>
      <span v-if="isAdmin()" class="pactions">
        <button v-if="p.state === 'awaiting-key'" class="btn" @click="act('connect')">connect</button>
        <button v-else-if="active" class="btn stop" @click="act('stop')">stop</button>
        <button v-else class="btn" @click="act('start')">start</button>
        <div v-if="!active" class="more-wrap">
          <button type="button" class="btn ghost more-btn" :aria-expanded="menu" @click="menu = !menu" aria-label="More actions">⋯</button>
          <div v-if="menu" class="more-menu">
            <button type="button" class="btn ghost" @click="act('archive')">archive</button>
          </div>
        </div>
      </span>
    </div>
    <p v-if="p.light" class="counts light-line">{{ p.light }}</p>
    <div v-if="!p.light" class="bar"><i v-if="ms" class="done" :style="{ width: (100 * ms.done) / ms.total + '%' }"></i><template v-else><i class="done" :style="{ width: pct(p.done) + '%' }"></i><i class="blocked" :style="{ width: pct(p.blocked) + '%' }"></i></template></div>
    <p v-if="!p.light" class="counts dim"><template v-if="ms">{{ ms.done }}/{{ ms.total }} milestones · </template>{{ p.done }} done · {{ p.open }} open · {{ p.blocked }} blocked</p>
    <p v-if="p.now" class="nowline" :title="p.now" :class="{ open: nowOpen }" @click="nowOpen = !nowOpen">{{ p.now }}</p>
    <p v-else class="nowline idle dim">idle</p>
    <div v-if="isAdmin() && p.pubKey" class="guide">
      <b>Next: give this project write access to {{ p.remote }}</b>
      <ol>
        <li>Create that repository on GitHub if it does not exist yet (empty: no README, no licence).</li>
        <li>Open <a :href="p.keysUrl" target="_blank" rel="noopener">the deploy-keys page</a>, title it <i>openloop</i>, paste the key below, tick <b>Allow write access</b>, press Add key.</li>
        <li>Come back and press <b>Connect</b>. The key works for this one repository only.</li>
      </ol>
      <pre class="key">{{ p.pubKey }}</pre>
      <button class="btn" @click="copyText(p.pubKey!)">copy key</button>
    </div>
    <details v-if="isAdmin() && p.state !== 'awaiting-key'" class="pfiles">
      <summary class="dim">Models, ROMs and other files</summary>
      <p class="dim">Models (1st try, then escalate; applies at the next start)</p>
      <RungSelect v-model="rungs" :models="models" /> <button class="btn" @click="saveLadder">save models</button>
      <p class="dim">Files in roms/ (never committed): <code v-for="a in p.assets" :key="a">{{ a }} </code><span v-if="!p.assets?.length">none yet</span></p>
      <input ref="file" type="file" /> <button class="btn" @click="upload">upload</button>
    </details>
  </article>
</template>
