<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ProofRow as Row } from '../types'
import ProofRow from './ProofRow.vue'

const props = defineProps<{ name: string; rows: Row[] }>()
const showAll = ref(false)
const labelled = computed(() => props.rows.filter((r) => !r.unlabelled))
const unlabelled = computed(() => props.rows.filter((r) => r.unlabelled && !r.group))
// a [ux] session's screenshots, one section per folder, newest session first
const sessions = computed(() => {
  const m = new Map<string, Row[]>()
  for (const r of props.rows) if (r.group) m.set(r.group, [...(m.get(r.group) ?? []), r])
  return [...m].sort((a, b) => b[0].localeCompare(a[0]))
})
</script>

<template>
  <div class="prooflist">
    <ProofRow v-for="r in labelled" :key="r.check" :name="name" :row="r" />
    <p v-if="!labelled.length" class="dim">no checks recorded yet</p>
    <details v-for="([g, rs], i) in sessions" :key="g" class="session" :open="i === 0">
      <summary>{{ g.replace(/^ux\//, 'play test · ') }} · {{ rs.length }} screenshots</summary>
      <ProofRow v-for="r in rs" :key="g + '/' + r.check" :name="name" :row="r" />
    </details>
    <template v-if="unlabelled.length">
      <button class="fold btn" @click="showAll = !showAll">{{ showAll ? 'hide' : `show (${unlabelled.length})` }} unlabelled frames</button>
      <template v-if="showAll"><ProofRow v-for="r in unlabelled" :key="r.check" :name="name" :row="r" /></template>
    </template>
  </div>
</template>
