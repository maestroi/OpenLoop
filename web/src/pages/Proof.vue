<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getJSON, projectPath } from '../api'
import { useProject } from '../store'
import type { ProofRow } from '../types'
import { countByStatus, milestoneSortKey, type StatusFilter } from '../proof'
import TopBar from '../components/TopBar.vue'
import ProofList from '../components/ProofList.vue'
import { milestoneName } from '../format'

const route = useRoute()
const router = useRouter()
const name = computed(() => String(route.params.name))
const all = ref<ProofRow[]>([])
const only = computed(() => String(route.query.m ?? '')) // ?m=M2: just that milestone's checks (from a header chip)
const statusFilter = ref<StatusFilter>('all')
const current = computed(() => all.value.filter((r) => !r.earlier))
const earlier = computed(() => all.value.filter((r) => r.earlier)) // checks and evidence of the goals before this one
const rows = computed(() => (only.value ? current.value.filter((r) => r.milestone === only.value) : current.value))
const labelledCurrent = computed(() => current.value.filter((r) => !r.unlabelled && !r.group))
const counts = computed(() => countByStatus(labelledCurrent.value))
const milestones = computed(() => {
  const set = new Set<string>()
  for (const r of labelledCurrent.value) if (r.milestone) set.add(r.milestone)
  return [...set].sort((a, b) => milestoneSortKey(a).localeCompare(milestoneSortKey(b)))
})
const error = ref('')
const load = async () => {
  try { all.value = await getJSON<ProofRow[]>(projectPath(name.value, '/proof')); error.value = '' } catch (e: any) { error.value = String(e.message ?? e) }
}
const { state } = useProject(name.value) // its proof events tell us when to re-read the list
load()
watch(() => JSON.stringify(state.value?.proof), load)
const titles = computed(() => Object.fromEntries((state.value?.milestones ?? []).map((m) => [m.id, m.title])))

const setMilestone = (m: string) => {
  const path = `/p/${encodeURIComponent(name.value)}/proof`
  router.push(m ? { path, query: { m } } : { path })
}
</script>

<template>
  <TopBar :name="name" />
  <main class="proofpage">
    <p v-if="error" class="err">{{ error }}</p>
    <div class="proof-toolbar">
      <p class="proof-counts" aria-live="polite">
        <span>{{ counts.pass }} pass</span>
        <span class="sep">·</span>
        <span :class="{ bad: counts.fail }">{{ counts.fail }} fail</span>
        <span class="sep">·</span>
        <span>{{ counts.pending }} pending</span>
        <template v-if="counts.retired">
          <span class="sep">·</span>
          <span>{{ counts.retired }} retired</span>
        </template>
      </p>
      <div class="proof-filters" role="group" aria-label="Filter by status">
        <button type="button" class="chip" :class="{ active: statusFilter === 'all' }" @click="statusFilter = 'all'">All</button>
        <button type="button" class="chip" :class="{ active: statusFilter === 'fail' }" @click="statusFilter = 'fail'">Fail</button>
        <button type="button" class="chip" :class="{ active: statusFilter === 'pending' }" @click="statusFilter = 'pending'">Pending</button>
        <button type="button" class="chip" :class="{ active: statusFilter === 'pass' }" @click="statusFilter = 'pass'">Pass</button>
      </div>
      <div v-if="milestones.length" class="proof-filters" role="group" aria-label="Filter by milestone">
        <button type="button" class="chip" :class="{ active: !only }" @click="setMilestone('')">All milestones</button>
        <button
          v-for="m in milestones"
          :key="m"
          type="button"
          class="chip"
          :class="{ active: only === m }"
          :title="titles[m]"
          @click="setMilestone(m)"
        >{{ m }}<template v-if="titles[m]"> {{ milestoneName(titles[m]) }}</template></button>
      </div>
    </div>
    <p v-if="only && titles[only]" class="dim">{{ only }}: {{ titles[only] }}</p>
    <ProofList :name="name" :rows="rows" :status-filter="statusFilter" :titles="titles" />
    <details v-if="!only && earlier.length" class="earlier">
      <summary>Earlier goals · {{ earlier.length }} checks and evidence</summary>
      <ProofList :name="name" :rows="earlier" :status-filter="statusFilter" />
    </details>
  </main>
</template>
