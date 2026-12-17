<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { getJSON, post, projectPath } from '../api'
import { kTok } from '../format'
import { useWhoami } from '../whoami'

interface Totals { sessions: number; sessionMs: number; tokens: Record<string, number> }
export interface Metrics extends Totals {
  startedAt?: string; verifiedMilestones: number; tokensPerVerifiedMilestone?: number
  budgetStops: number; budgetStopPct?: number; endReasons: Record<string, number>; toolCallPct: Record<string, number>
  milestones: Record<string, Totals & { verified: boolean }>; firstHumanPlayableMs?: number; firstPlayTestPassedMs?: number; fullAcceptanceMs?: number
}
const props = defineProps<{ name: string }>()
const { isAdmin } = useWhoami()
const m = ref<Metrics | null>(null)
const msg = ref('')
const load = async () => { m.value = await getJSON<Metrics>(projectPath(props.name, '/metrics')).catch(() => m.value) }
let timer: ReturnType<typeof setInterval>
onMounted(() => { load(); timer = setInterval(load, 30000) })
onBeforeUnmount(() => clearInterval(timer))

const dur = (ms?: number) => {
  if (ms == null) return '—'
  const min = Math.round(ms / 60000)
  return min >= 60 ? `${Math.floor(min / 60)}h${String(min % 60).padStart(2, '0')}m` : `${min}m`
}
const tok = (t?: Record<string, number>) => kTok(Object.values(t ?? {}).reduce((a, b) => a + b, 0))
const pct = (o: Record<string, number>) => Object.entries(o).sort((a, b) => b[1] - a[1]).map(([k, v]) => `${k} ${Math.round(v)}%`).join(' · ')
const reasons = computed(() => Object.entries(m.value?.endReasons ?? {}).sort((a, b) => b[1] - a[1]).map(([k, v]) => `${k} ${v}`).join(' · '))
const rows = computed(() => Object.entries(m.value?.milestones ?? {}).map(([k, v]) => ({ name: k.split(/ [—-] |\(check:/)[0].slice(0, 70), ...v })))

async function playable() {
  if (!confirm('Record that a person played the current build and it works?')) return
  try { msg.value = (await post<{ message?: string }>(projectPath(props.name, '/playable'))).message ?? 'recorded'; load() } catch (e: any) { msg.value = String(e.message ?? e) }
}
</script>

<template>
  <section class="card metricscard">
    <h2>Run metrics <span v-if="m?.startedAt" class="dim">· since {{ m.startedAt.slice(0, 16).replace('T', ' ') }} UTC</span>
      <button v-if="isAdmin() && m?.startedAt" class="btn small right" @click="playable">played it: works</button></h2>
    <p v-if="msg" class="dim">{{ msg }}</p>
    <p v-if="!m?.startedAt" class="dim">no metrics yet: the loop records them from its next start on the current binary</p>
    <template v-else>
      <dl class="mgrid">
        <div><dt title="first [ux] item: a blind tester played the real product and it passed">first play-test passed</dt><dd>{{ dur(m.firstPlayTestPassedMs) }}</dd></div>
        <div><dt title="you pressed 'played it: works'">you played it</dt><dd>{{ dur(m.firstHumanPlayableMs) }}</dd></div>
        <div><dt>all checks green</dt><dd>{{ dur(m.fullAcceptanceMs) }}</dd></div>
        <div><dt>milestones verified</dt><dd>{{ m.verifiedMilestones }}</dd></div>
        <div><dt>sessions</dt><dd>{{ m.sessions }} <span class="dim">({{ dur(m.sessionMs) }} model)</span></dd></div>
        <div><dt>tokens</dt><dd>{{ tok(m.tokens) }} <span v-if="m.tokensPerVerifiedMilestone" class="dim">({{ kTok(m.tokensPerVerifiedMilestone) }}/milestone)</span></dd></div>
        <div><dt>budget stops</dt><dd>{{ m.budgetStops }} <span v-if="m.budgetStopPct != null" class="dim">({{ Math.round(m.budgetStopPct) }}%)</span></dd></div>
      </dl>
      <p class="dim small">ends: {{ reasons || '—' }}</p>
      <p class="dim small">tools: {{ pct(m.toolCallPct) || '—' }}</p>
      <table v-if="rows.length">
        <thead><tr><th>milestone</th><th>sessions</th><th>model time</th><th>tokens</th><th></th></tr></thead>
        <tbody>
          <tr v-for="r in rows" :key="r.name"><td :title="r.name">{{ r.name }}</td><td>{{ r.sessions }}</td><td>{{ dur(r.sessionMs) }}</td><td>{{ tok(r.tokens) }}</td><td>{{ r.verified ? '✓' : '' }}</td></tr>
        </tbody>
      </table>
    </template>
  </section>
</template>
