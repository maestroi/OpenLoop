<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { getJSON } from '../api'

type Model = { model:string; effort:string }
type Window = { windowDurationMins:number; usedPercent:number; resetsAt:number }
type Limits = { at:number; windows: Window[] | null }
type Account = { models:Record<string,Model>; Claude:Limits; Codex:Limits }
const props = defineProps<{provider:string; today:number; max:number; revision:number}>()
const data = ref<Account>()
const loading = ref(false)
const now = ref(Date.now())
const model = computed(() => data.value?.models?.[props.provider])
const quota = computed(() => props.provider==='Claude' ? data.value?.Claude : data.value?.Codex)
const windows = computed(() => quota.value?.windows?.filter(w => w.resetsAt*1000 > now.value) || [])
const stamp = (unix:number) => new Date(unix*1000).toLocaleString(undefined,{weekday:'short',hour:'2-digit',minute:'2-digit'})
const duration = (m:number) => m===10080 ? 'Weekly' : m%60===0 ? (m/60)+'h' : m+'m'
const left = (w:Window) => Math.max(0,100-Math.round(w.usedPercent))
async function load() {
  if (loading.value) return
  loading.value=true
  try { data.value=await getJSON<Account>('/api/workspace/usage') }
  catch { data.value=undefined }
  finally { loading.value=false }
}
let timer: ReturnType<typeof setInterval>
onMounted(()=>{ load(); timer=setInterval(()=>now.value=Date.now(),30000) })
onBeforeUnmount(()=>clearInterval(timer))
watch(()=>props.revision,load)
</script>
<template>
  <div class="allowance" v-if="provider">
    <div class="model">
      <strong>{{ model?.model || 'CLI default' }}</strong>
      <span v-if="model?.effort">{{ model.effort }} effort</span>
      <span v-if="max" :class="{warn:today>=max}">OpenLoop {{ today }}/{{ max }} calls today</span>
    </div>
    <div class="limits">
      <template v-if="windows.length">
        <span v-for="w in windows" :key="w.windowDurationMins" :class="{warn:left(w)<=10}">
          {{ duration(w.windowDurationMins) }} · {{ left(w) }}% left · resets {{ stamp(w.resetsAt) }}
        </span>
        <span v-if="quota">As of {{ stamp(quota.at) }}</span>
      </template>
      <span v-else-if="provider==='Claude'">Claude reports limits with replies when available.</span>
      <span v-else>{{ loading ? 'Checking allowance…' : 'Subscription limits unavailable' }}</span>
      <button v-if="provider==='Codex'" type="button" :disabled="loading" @click="load">Refresh</button>
    </div>
  </div>
</template>
<style scoped>
.allowance { font-size:12px; color:var(--dim); margin:6px 0 10px }
.model,.limits { display:flex; flex-wrap:wrap; align-items:center; gap:4px 12px }
.model strong { color:var(--fg) }
.model span:last-child { margin-left:auto }
.limits { margin-top:4px }
.limits button { font:inherit; border:0; color:var(--accent); background:none; cursor:pointer; padding:0 }
.limits .warn { color:var(--warn) }
@media(max-width:550px){ .allowance { font-size:11px } }
</style>
