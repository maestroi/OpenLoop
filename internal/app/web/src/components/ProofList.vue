<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ProofRow as Row } from '../types'
import { matchesStatusFilter, milestoneSortKey, proofStatusRank, type StatusFilter } from '../proof'
import ProofRow from './ProofRow.vue'
import { milestoneName } from '../format'

const props = withDefaults(defineProps<{ name: string; rows: Row[]; statusFilter?: StatusFilter; titles?: Record<string, string> }>(), {
  statusFilter: 'all',
})
const showAll = ref(false)
const labelled = computed(() => props.rows.filter((r) => !r.unlabelled))
const unlabelled = computed(() => props.rows.filter((r) => r.unlabelled && !r.group))
// a [ux] session's screenshots, one section per folder, newest session first
const sessions = computed(() => {
  const m = new Map<string, Row[]>()
  for (const r of props.rows) if (r.group) m.set(r.group, [...(m.get(r.group) ?? []), r])
  return [...m].sort((a, b) => b[0].localeCompare(a[0]))
})

const sortRows = (list: Row[]) =>
  [...list].sort((a, b) => {
    const d = proofStatusRank(a) - proofStatusRank(b)
    if (d) return d
    return a.check.localeCompare(b.check)
  })

const groups = computed(() => {
  const filtered = labelled.value.filter((r) => matchesStatusFilter(r, props.statusFilter))
  const map = new Map<string, Row[]>()
  for (const r of filtered) {
    const key = r.milestone || ''
    map.set(key, [...(map.get(key) ?? []), r])
  }
  const keys = [...map.keys()].sort((a, b) => {
    if (!a) return 1
    if (!b) return -1
    return milestoneSortKey(a).localeCompare(milestoneSortKey(b))
  })
  return keys.map((key) => ({
    key,
    label: key || 'No milestone',
    title: props.titles?.[key] ?? '',
    rows: sortRows(map.get(key) ?? []),
  }))
})
</script>

<template>
  <div class="prooflist">
    <p v-if="!labelled.length" class="dim">no checks recorded yet</p>
    <p v-else-if="!groups.length" class="dim">no checks match this filter</p>
    <section v-for="g in groups" :key="g.key || '_none'" class="proof-group">
      <h3 class="proof-group-title" :title="g.title">{{ g.label }}<span v-if="g.title" class="mname"> · {{ milestoneName(g.title) }}</span> <span class="dim">· {{ g.rows.length }} checks</span></h3>
      <table class="prooftable">
        <thead>
          <tr>
            <th class="col-status">Status</th>
            <th class="col-name">Check</th>
            <th class="col-mile">Milestone</th>
            <th class="col-ev">Evidence</th>
            <th class="col-meta">Meta</th>
            <th class="col-act"></th>
          </tr>
        </thead>
        <tbody>
          <ProofRow v-for="r in g.rows" :key="r.check" :name="name" :row="r" />
        </tbody>
      </table>
    </section>
    <details v-for="([g, rs], i) in sessions" :key="g" class="session" :open="i === 0">
      <summary>{{ g.replace(/^ux\//, 'play test · ') }} · {{ rs.length }} screenshots</summary>
      <table class="prooftable">
        <tbody>
          <ProofRow v-for="r in rs" :key="g + '/' + r.check" :name="name" :row="r" />
        </tbody>
      </table>
    </details>
    <template v-if="unlabelled.length">
      <button class="fold btn" @click="showAll = !showAll">{{ showAll ? 'hide' : `show (${unlabelled.length})` }} unlabelled frames</button>
      <table v-if="showAll" class="prooftable">
        <tbody>
          <ProofRow v-for="r in unlabelled" :key="r.check" :name="name" :row="r" />
        </tbody>
      </table>
    </template>
  </div>
</template>
