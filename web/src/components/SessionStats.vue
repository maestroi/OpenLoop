<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getJSON, projectPath } from '../api'

interface Row { role: string; model: string; n: number; avgTime: string; avgTok: number; avgCtx: string }
const props = defineProps<{ name: string }>()
const rows = ref<Row[]>([])
onMounted(async () => { rows.value = await getJSON<Row[]>(projectPath(props.name, '/stats')).catch(() => []) })
</script>

<template>
  <section class="card">
    <h2>Sessions (averages)</h2>
    <table>
      <thead><tr><th>role</th><th>model</th><th>n</th><th>avg time</th><th>tok/s</th><th>ctx</th></tr></thead>
      <tbody>
        <tr v-for="r in rows" :key="r.role + r.model"><td>{{ r.role }}</td><td>{{ r.model }}</td><td>{{ r.n }}</td><td>{{ r.avgTime }}</td><td>{{ r.avgTok }}</td><td>{{ r.avgCtx }}</td></tr>
      </tbody>
    </table>
  </section>
</template>
