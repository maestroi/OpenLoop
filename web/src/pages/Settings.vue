<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON, post, projectPath } from '../api'
import { useWhoami } from '../whoami'
import TopBar from '../components/TopBar.vue'
import ProjectControls from '../components/ProjectControls.vue'

interface Settings { path: string; rev: string; ladder: string; managed: boolean; endpoints: { name: string; up: boolean }[] }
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

async function save() {
  const ladder = rungs.value.filter((r) => r).join(',')
  try { msg.value = (await post<{ message?: string }>(projectPath(name.value, '/ladder'), { ladder })).message ?? 'saved' } catch (e: any) { msg.value = String(e.message ?? e) }
}
</script>

<template>
  <TopBar :name="name" />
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
        <select v-for="(_, i) in rungs" :key="i" v-model="rungs[i]"><option value="">–</option><option v-for="m in models" :key="m">{{ m }}</option></select>
        <button class="btn" @click="save">save ladder</button>
        <span v-if="msg" class="dim"> {{ msg }}</span>
        <h2>Loop</h2>
        <ProjectControls :name="name" />
      </template>
    </section>
  </main>
</template>
