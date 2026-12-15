<script setup lang="ts">
import { computed } from 'vue'
import { lineClass, roleHelp, roleLabel } from '../format'

// One log line, coloured like the old dashboard: the whole line by outcome, the role name by role, timestamp and model dimmed.
// Text only (interpolation); nothing here becomes HTML.
const props = defineProps<{ text: string }>()
const roleRe = /^(\[[^\]]+\]) (increment|review|qa|lead|triage|split|tighten|refine|analyze|curate|handoff|bug-hunt|bootstrap[^ :[]*|ux|devops|research)( \[[^\]]*\])?/
const parts = computed(() => {
  const m = roleRe.exec(props.text)
  if (m) return { ts: m[1], role: m[2], model: m[3] ?? '', rest: props.text.slice(m[0].length) }
  const t = /^(\[[^\]]+\])(.*)$/.exec(props.text)
  return t ? { ts: t[1], role: '', model: '', rest: t[2] } : { ts: '', role: '', model: '', rest: props.text }
})
</script>

<template>
  <div class="ln" :class="lineClass(text)"><span v-if="parts.ts" class="ts">{{ parts.ts }}</span><template v-if="parts.role">{{ ' ' }}<b :class="'ro-' + (parts.role.startsWith('bootstrap') ? 'bootstrap' : parts.role)" :title="roleHelp(parts.role)">{{ roleLabel(parts.role) }}</b><span class="mdl">{{ parts.model }}</span></template>{{ parts.rest }}</div>
</template>
