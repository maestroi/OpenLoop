<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import { getText } from '../api'
import type { ProofRow } from '../types'

const props = defineProps<{ name: string; row: ProofRow }>()
const emit = defineEmits<{ close: [] }>()

const panel = ref<HTMLElement | null>(null)
const img = (f: string) => `/evidence?p=${encodeURIComponent(props.name)}&f=${encodeURIComponent(f)}`
const isImage = (f?: string) => !!f && /\.(png|ppm)$/i.test(f)

const reportText = ref('')
const reportErr = ref('')
const reportLoading = ref(false)

const state = () => (!props.row.ran ? (props.row.lastPass ? 'passed' : 'pending') : props.row.pass ? 'pass' : 'fail')
const pillClass = () => (!props.row.ran ? (props.row.lastPass ? 'ok faint' : 'idle') : props.row.pass ? 'ok' : 'bad')

async function loadReport() {
  const f = props.row.report
  if (!f) { reportText.value = ''; reportErr.value = ''; return }
  reportLoading.value = true
  reportErr.value = ''
  try {
    reportText.value = await getText(img(f))
  } catch (e: any) {
    reportText.value = ''
    reportErr.value = String(e?.message ?? e)
  } finally {
    reportLoading.value = false
  }
}

onMounted(async () => {
  await nextTick()
  panel.value?.focus()
  loadReport()
})
watch(() => props.row.report, loadReport)
</script>

<template>
  <dialog class="ev-dlg create-dlg" open @keydown.escape.prevent="emit('close')">
    <div class="create-scrim" @click="emit('close')" />
    <div ref="panel" class="ev-panel create-panel card" role="dialog" aria-modal="true" aria-labelledby="ev-title" tabindex="-1">
      <div class="create-head">
        <h2 id="ev-title">{{ row.check }}</h2>
        <span class="pill" :class="pillClass()">{{ state() }}</span>
        <span v-if="row.milestone" class="tag">{{ row.milestone }}</span>
        <button type="button" class="btn ghost" @click="emit('close')" aria-label="Close">Close</button>
      </div>
      <div class="ev-panes">
        <figure v-if="isImage(row.ours)" class="ev-pane">
          <figcaption>ours</figcaption>
          <img :src="img(row.ours!)" alt="ours" />
        </figure>
        <figure v-if="isImage(row.ref)" class="ev-pane">
          <figcaption>reference</figcaption>
          <img :src="img(row.ref!)" alt="reference" />
        </figure>
        <figure v-if="isImage(row.ours) && isImage(row.ref)" class="ev-pane">
          <figcaption>diff</figcaption>
          <div class="diff" title="difference overlay: black = identical">
            <img :src="img(row.ref!)" alt="" /><img :src="img(row.ours!)" alt="" class="over" />
          </div>
        </figure>
        <div v-if="row.report" class="ev-pane report-pane">
          <span class="cap">report</span>
          <p v-if="reportLoading" class="dim">loading…</p>
          <p v-else-if="reportErr" class="err">{{ reportErr }}</p>
          <pre v-else class="report">{{ reportText }}</pre>
        </div>
      </div>
      <p v-if="!isImage(row.ours) && !isImage(row.ref) && !row.report" class="dim">no evidence files for this check</p>
    </div>
  </dialog>
</template>
