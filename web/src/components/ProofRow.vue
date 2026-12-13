<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ProofRow } from '../types'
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
// no run recorded yet (runs are logged from this version on): fall back to the loop's last-pass state
const state = computed(() => (props.row.retired ? 'retired' : !props.row.ran ? (props.row.lastPass ? 'passed' : 'pending') : isRatchet.value ? 'ratchet' : props.row.pass ? 'pass' : 'fail'))
// footer: when the result last changed, else the commit it last passed at
const foot = computed(() => (when.value ? `since ${when.value}` : props.row.lastPass ? `last passed at ${props.row.lastPass}` : 'no run recorded yet'))
const when = computed(() => (props.row.when ? new Date(props.row.when * 1000).toLocaleString() : ''))
const hasEvidence = computed(() => !!(props.row.ours || props.row.ref || props.row.report))
</script>

<template>
  <div class="proofrow">
    <div class="head" @click="open = !open">
      <b class="name" :title="row.check">{{ row.check }}</b>
      <span class="pill" :title="row.retired" :class="row.retired ? 'idle' : !row.ran ? (row.lastPass ? 'ok faint' : 'idle') : row.pass ? 'ok' : 'bad'">{{ state }}</span>
    </div>
    <div
      v-if="row.ours || row.ref || row.report"
      class="frames"
      role="button"
      tabindex="0"
      title="Open evidence"
      @click.stop="viewing = true"
      @keydown.enter.prevent.stop="viewing = true"
    >
      <figure v-if="row.ours"><img :src="img(row.ours)" alt="ours" /><figcaption>ours</figcaption></figure>
      <figure v-if="row.ref"><img :src="img(row.ref)" alt="reference" /><figcaption>reference</figcaption></figure>
      <span v-if="row.report && !row.ours && !row.ref" class="dim open-ev">view report ▸</span>
    </div>
    <p v-if="row.retired" class="dim retired">{{ row.retired }}</p>
    <div class="foot">
      <span v-if="row.milestone" class="tag">{{ row.milestone }}</span>
      <span v-if="isRatchet" class="metric">{{ row.metric }} <span class="arrow">{{ arrow }}</span></span>
      <span class="dim">{{ foot }}</span>
      <button v-if="hasEvidence" type="button" class="btn ghost small view-ev" @click.stop="viewing = true">view</button>
    </div>
    <div v-if="open" class="detail">
      <ul v-if="row.trend && row.trend.length" class="history">
        <li v-for="(m, i) in row.trend" :key="i">{{ m }}</li>
      </ul>
      <div v-if="row.ours && row.ref" class="diff" title="difference overlay: black = identical">
        <img :src="img(row.ref)" alt="" /><img :src="img(row.ours)" alt="" class="over" />
      </div>
      <pre v-if="row.report" class="report-hint dim">report: {{ row.report }}</pre>
    </div>
    <EvidenceViewer v-if="viewing" :name="name" :row="row" @close="viewing = false" />
  </div>
</template>
