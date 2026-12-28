<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import type { LightStep, LightView, Overview } from '../types'
import { elapsed } from '../format'
import { post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{ o: Overview; light: LightView }>()
defineEmits<{ 'show-goal': [] }>()
const { isAdmin } = useWhoami()
const tick = ref(Date.now())
const timer = setInterval(() => (tick.value = Date.now()), 1000)
onBeforeUnmount(() => clearInterval(timer))

const parts = computed(() => props.light.parts ?? [])
const title = (s: LightStep) => ({ build: 'Build', round: `Round ${s.n}`, fix: 'Fix', checks: 'All checks, earlier goals too' })[s.kind]
const mark = (s: LightStep) => ({ running: '●', done: '✓', cut: '–' })[s.state]
const time = (s: LightStep) => (!s.start ? '' : s.state === 'running' ? elapsed(s.start, tick.value) : s.end ? elapsed(s.start, s.end * 1000) : '')
const many = (n: number) => `${n} ${n === 1 ? 'fault' : 'faults'}`
function result(s: LightStep, i: number): string {
  if (s.note) return s.note
  if (s.state === 'cut') return 'interrupted'
  if (s.state === 'running') return { build: 'one session builds it', round: 'checks, then a visitor tries it', fix: `fixing ${many(last(i)?.faults.length ?? 0)}`, checks: 'running' }[s.kind]
  if (s.kind === 'round' || s.kind === 'checks') return (s.faults.length ? many(s.faults.length) : 'nothing wrong') + (s.blind ? ' · nobody looked at the pictures' : '')
  return ''
}
// the step whose faults a fix works on
const last = (i: number) => props.light.steps.slice(0, i).reverse().find((s) => s.kind === 'round' || s.kind === 'checks')
const opens = (s: LightStep) => !!(s.faults.length || s.pics.length || s.left?.length)
const faultLabel = { open: 'open', later: 'waits for the last part', fixing: 'being fixed', fixed: 'fixed', back: 'came back' }
const img = (f: string) => `/evidence?p=${encodeURIComponent(props.o.name)}&f=${encodeURIComponent(f)}`
const picName = (f: string) => f.replace(/^.*\//, '').replace(/^look-\d+-/, '').replace(/\.\w+$/, '').replace(/[-_]/g, ' ')
// a picture opens over the page; ctrl or middle click still opens a tab
const box = ref<HTMLDialogElement | null>(null)
const shown = ref<{ pics: string[]; at: number } | null>(null)
async function show(pics: string[], at: number) {
  shown.value = { pics, at }
  await nextTick()
  box.value?.showModal()
}
function turn(by: number) {
  const s = shown.value
  if (s) s.at = (s.at + by + s.pics.length) % s.pics.length
}
const newest = computed(() => props.light.steps.reduce((at, s, i) => (opens(s) ? i : at), -1))
const canPlan = computed(() => isAdmin() && props.light.end !== 'met' && props.o.mode?.mode !== 'plan')

const msg = ref('')
async function fullPlan() {
  if (!confirm('Go on with a full plan? The light rounds stop after the step that runs now, and what is built stays.')) return
  try { msg.value = (await post<{ message?: string }>(projectPath(props.o.name, '/mode'), { mode: 'plan' })).message ?? 'ok' } catch (e: any) { msg.value = String(e.message ?? e) }
}
</script>

<template>
  <section class="card light">
    <h2>Light run
      <span class="right more">
        <button type="button" class="text-btn" @click="$emit('show-goal')">goal</button>
        <template v-if="canPlan"> · <button type="button" class="text-btn" @click="fullPlan">use a full plan instead</button></template>
      </span>
    </h2>
    <p v-if="msg" class="dim" role="status">{{ msg }}</p>
    <p v-if="light.end === 'met'" class="light-end good">Done: the last round found nothing and every check passes.</p>
    <p v-else-if="light.end" class="light-end bad">Stopped: {{ light.end }}</p>
    <p v-if="o.mode?.why" class="dim">{{ o.mode.why }}</p>
    <ol v-if="parts.length > 1" class="light-parts">
      <li v-for="(p, i) in parts" :key="i" :class="{ now: i === light.part, later: i > light.part }">{{ p }}</li>
    </ol>
    <ol class="light-steps">
      <li v-for="(s, i) in light.steps" :key="i" :class="s.state">
        <p v-if="parts.length > 1 && s.kind === 'build'" class="light-part">Part {{ s.part + 1 }}</p>
        <component :is="opens(s) ? 'details' : 'div'" class="light-step" :open="i === newest || undefined">
          <component :is="opens(s) ? 'summary' : 'div'" class="light-row">
            <span class="mark" :title="s.state">{{ mark(s) }}</span>
            <b>{{ title(s) }}</b>
            <span class="what">{{ result(s, i) }}</span>
            <time>{{ time(s) }}</time>
          </component>
          <ul v-if="s.faults.length" class="light-faults">
            <li v-for="(f, k) in s.faults" :key="k"><span class="fault" :class="f.state">{{ faultLabel[f.state] }}</span> <span class="told">{{ f.text }}</span></li>
          </ul>
          <ul v-if="s.left?.length" class="light-faults">
            <li v-for="(f, k) in s.left" :key="k"><span class="fault left">left as is</span> <span class="told">{{ f.text }} <small class="dim">Why: {{ f.why }}</small></span></li>
          </ul>
          <div v-if="s.pics.length" class="light-pics">
            <a v-for="(p, k) in s.pics" :key="p" :href="img(p)" target="_blank" rel="noopener" aria-haspopup="dialog" @click.exact.prevent="show(s.pics, k)"><img :src="img(p)" :alt="picName(p)" loading="lazy" /><small>{{ picName(p) }}</small></a>
          </div>
        </component>
      </li>
    </ol>
    <dialog v-if="shown" ref="box" class="pic-dlg" :aria-label="picName(shown.pics[shown.at])" @close="shown = null" @click.self="box?.close()"
      @keydown.left.prevent="turn(-1)" @keydown.right.prevent="turn(1)">
      <div class="pic-head">
        <b>{{ picName(shown.pics[shown.at]) }}</b>
        <template v-if="shown.pics.length > 1">
          <span class="dim">{{ shown.at + 1 }} of {{ shown.pics.length }}</span>
          <button type="button" class="btn ghost" aria-label="Previous picture" @click="turn(-1)">←</button>
          <button type="button" class="btn ghost" aria-label="Next picture" @click="turn(1)">→</button>
        </template>
        <button type="button" class="btn ghost" @click="box?.close()">Close</button>
      </div>
      <a :href="img(shown.pics[shown.at])" target="_blank" rel="noopener" title="Open the original in a new tab"><img :src="img(shown.pics[shown.at])" :alt="picName(shown.pics[shown.at])" /></a>
    </dialog>
  </section>
</template>
