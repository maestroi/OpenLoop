<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON, post, projectPath } from '../api'
import { useWhoami } from '../whoami'
import ProjectControls from '../components/ProjectControls.vue'
import RungSelect from '../components/RungSelect.vue'

interface Consult { key: boolean; on: boolean; model: string; today: number; max: number }
interface Operator { demo?: boolean; codex: boolean; token: boolean; today: number; max: number }
interface Settings { path: string; rev: string; ladder: string; managed: boolean; endpoints: { name: string; up: boolean }[]; consult: Consult; operator: Operator }
const route = useRoute()
const name = computed(() => String(route.params.name))
const { isAdmin } = useWhoami()
const s = ref<Settings | null>(null)
const models = ref<string[]>([])
const rungs = ref<string[]>(['', '', ''])
const msg = ref('')

onMounted(async () => {
  s.value = await getJSON<Settings>(projectPath(name.value, '/settings'))
  models.value = (await getJSON<string[] | null>('/api/models').catch(() => null)) ?? []
  const cur = s.value.ladder ? s.value.ladder.split(',').map((x) => x.trim()) : []
  rungs.value = [cur[0] ?? '', cur[1] ?? '', cur[2] ?? '']
  for (const m of cur) if (m && !models.value.includes(m)) models.value.push(m) // keep a rung the catalog does not list
})

const consultMsg = ref('')
async function toggleConsult() {
  if (!s.value) return
  const on = !s.value.consult.on
  try {
    consultMsg.value = (await post<{ message?: string }>(projectPath(name.value, '/consult'), { on })).message ?? ''
    s.value.consult.on = on
  } catch (e: any) { consultMsg.value = String(e.message ?? e) }
}

async function save() {
  const ladder = rungs.value.filter((r) => r).join(',')
  try { msg.value = (await post<{ message?: string }>(projectPath(name.value, '/ladder'), { ladder })).message ?? 'saved' } catch (e: any) { msg.value = String(e.message ?? e) }
}
</script>

<template>
  <main class="settings">
    <section v-if="s" class="card">
      <h2>Project</h2>
      <dl>
        <dt>path</dt><dd>{{ s.path }}</dd>
        <dt>openloop rev</dt><dd>{{ s.rev }}</dd>
        <dt>endpoints</dt><dd><span v-for="e in s.endpoints" :key="e.name" class="pill" :class="e.up ? 'ok' : 'bad'">{{ e.name }} {{ e.up ? 'up' : 'down' }}</span><span v-if="!s.endpoints.length" class="dim">none</span></dd>
      </dl>
      <template v-if="isAdmin() && s.managed">
        <h2>Model ladder</h2>
        <p class="dim">attempt 1 uses the first rung, attempt 2 the second, … (applies at the next start)</p>
        <RungSelect v-model="rungs" :models="models" />
        <button class="btn" @click="save">save ladder</button>
        <span v-if="msg" class="dim"> {{ msg }}</span>
        <h2>Consultant</h2>
        <p class="dim">A stronger outside model, read-only, called only when a plan lineage stays stuck after the local rethink. It diagnoses into HINTS.md; the local model still writes all code. Every call is logged in INTERVENTIONS.md.</p>
        <p v-if="!s.consult.key" class="dim">No key: put the Cursor API key in <code>~/.config/openloop/cursor.key</code> on the VM (mode 600).</p>
        <p v-else>
          <button class="btn" @click="toggleConsult">{{ s.consult.on ? 'turn off' : 'turn on' }}</button>
          <span class="pill" :class="s.consult.on ? 'ok' : 'bad'">{{ s.consult.on ? 'on' : 'off' }}</span>
          <span class="dim"> {{ s.consult.model }} · {{ s.consult.today }}/{{ s.consult.max }} calls today</span>
          <span v-if="consultMsg" class="dim"> · {{ consultMsg }}</span>
        </p>
        <h2>Operator chat</h2>
        <router-link v-if="!s.operator?.demo" :to="'/p/'+encodeURIComponent(name)+'/operator/legacy'">Claude inbox tools</router-link>
        <p>Codex · {{ s.operator?.codex ? 'CLI and credentials detected' : 'Set up codex login on the service account' }}</p>
        <p>Claude Code · {{ s.operator?.token ? 'Credentials detected' : 'Run claude auth login on the service account' }}</p>
        <p v-if="s.operator" class="dim">{{ s.operator.today }}/{{ s.operator.max }} calls today across both providers. Logins may expire.</p>
        <h2>Loop</h2>
        <p class="dim">Start, stop and restart live here so Overview stays a glance surface (especially on a phone).</p>
        <ProjectControls :name="name" />
      </template>
    </section>
  </main>
</template>
