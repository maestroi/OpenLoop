<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getJSON, projectPath } from '../api'
import { roleHelp, roleLabel } from '../format'

interface Row {
  role: string; model: string; n: number; avgTime: string; avgTok: number; avgCtx: string
  avgSteps: number; avgTools: number; avgOut: string; toolErrs: number; totalTime: string
}
// compact: the overview's version (no model column; the ladder is in the header)
const props = defineProps<{ name: string; compact?: boolean }>()
const rows = ref<Row[]>([])
onMounted(async () => { rows.value = await getJSON<Row[]>(projectPath(props.name, '/stats')).catch(() => []) })
</script>

<template>
  <section class="card sessstats" :class="{ compact }">
    <h2>Sessions (averages per session)</h2>
    <table>
      <thead><tr><th>role</th><th v-if="!compact">model</th><th>n</th><th>avg time</th><th>total</th><th>tok/s</th><th>ctx</th><th>out</th><th>steps</th><th>tools</th><th title="tool calls that returned an error, all sessions">tool err</th></tr></thead>
      <tbody>
        <tr v-for="r in rows" :key="r.role + r.model">
          <td><b :class="'ro-' + r.role" :title="roleHelp(r.role)">{{ roleLabel(r.role) }}</b></td><td v-if="!compact">{{ r.model }}</td><td>{{ r.n }}</td><td>{{ r.avgTime }}</td><td>{{ r.totalTime }}</td>
          <td>{{ r.avgTok }}</td><td>{{ r.avgCtx }}</td><td>{{ r.avgOut }}</td><td>{{ r.avgSteps }}</td><td>{{ r.avgTools }}</td><td :class="{ err: r.toolErrs > 0 }">{{ r.toolErrs }}</td>
        </tr>
        <tr v-if="!rows.length"><td colspan="11" class="dim">no finished sessions yet</td></tr>
      </tbody>
    </table>
  </section>
</template>
