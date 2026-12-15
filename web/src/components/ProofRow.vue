<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ProofRow } from '../types'
import { pillClass, proofStatus } from '../proof'
import { since } from '../format'
import EvidenceViewer from './EvidenceViewer.vue'

const props = defineProps<{ name: string; row: ProofRow }>()
const open = ref(false)
const viewing = ref(false)
const img = (f: string) => `/evidence?p=${encodeURIComponent(props.name)}&f=${encodeURIComponent(f)}`
const isRatchet = computed(() => props.row.metric !== undefined)
const arrow = computed(() => {
  const t = props.row.trend ?? []
  if (t.length < 2) return ''
  const d = t[t.length - 1] - t[t.length - 2]
  return d > 0 ? '↑' : d < 0 ? '↓' : '→'
})
const state = computed(() => proofStatus(props.row))
const foot = computed(() => (when.value ? `${props.row.pass ? 'passing' : 'failing'} since ${when.value}` + (props.row.last ? ` · last run ${since(props.row.last * 1000, Date.now())}` : '') : props.row.lastPass ? `last passed at ${props.row.lastPass}` : 'no run recorded yet'))
const when = computed(() => (props.row.when ? new Date(props.row.when * 1000).toLocaleString() : ''))
const hasEvidence = computed(() => !!(props.row.ours || props.row.ref || props.row.report))
const pill = computed(() => pillClass(props.row))
</script>

<template>
  <tr class="proofrow" :class="{ open }" @click="open = !open">
    <td class="col-status">
      <span class="pill" :title="row.retired" :class="pill">{{ state }}</span>
    </td>
    <td class="col-name">
      <b class="name" :title="row.check">{{ row.check }}</b>
      <code v-if="row.cmd" class="cmd" :title="row.cmd">{{ row.cmd }}</code>
      <p v-if="row.retired" class="dim retired">{{ row.retired }}</p>
    </td>
    <td class="col-mile">
      <span v-if="row.milestone" class="tag">{{ row.milestone }}</span>
      <span v-else class="dim">—</span>
    </td>
    <td class="col-ev">
      <div
        v-if="row.ours || row.ref || row.report"
        class="frames thumbs"
        role="button"
        tabindex="0"
        title="Open evidence"
        @click.stop="viewing = true"
        @keydown.enter.prevent.stop="viewing = true"
      >
        <figure v-if="row.ours"><img :src="img(row.ours)" alt="ours" /></figure>
        <figure v-if="row.ref"><img :src="img(row.ref)" alt="reference" /></figure>
        <span v-if="row.report && !row.ours && !row.ref" class="dim open-ev">report ▸</span>
      </div>
      <span v-else-if="row.tail" class="dim open-ev">output ▸</span>
      <span v-else class="dim">—</span>
    </td>
    <td class="col-meta">
      <span v-if="isRatchet" class="metric">{{ row.metric }} <span class="arrow">{{ arrow }}</span></span>
      <span class="dim meta-when">{{ foot }}</span>
    </td>
    <td class="col-act">
      <button v-if="hasEvidence" type="button" class="btn ghost small view-ev" @click.stop="viewing = true">view</button>
    </td>
  </tr>
  <tr v-if="open" class="proof-detail">
    <td colspan="6">
      <div class="detail">
        <ul v-if="row.trend && row.trend.length" class="history">
          <li v-for="(m, i) in row.trend" :key="i">{{ m }}</li>
        </ul>
        <div v-if="row.ours && row.ref" class="diff" title="difference overlay: black = identical">
          <img :src="img(row.ref)" alt="" /><img :src="img(row.ours)" alt="" class="over" />
        </div>
        <pre v-if="row.report" class="report-hint dim">report: {{ row.report }}</pre>
        <pre v-if="row.cmd" class="check-out"><b>$ {{ row.cmd }}</b>{{ row.tail ? '\n' + row.tail : '\n(no output recorded)' }}</pre>
      </div>
    </td>
  </tr>
  <Teleport to="body">
    <EvidenceViewer v-if="viewing" :name="name" :row="row" @close="viewing = false" />
  </Teleport>
</template>
