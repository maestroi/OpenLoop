<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON, projectPath } from '../api'
import { connectEvents } from '../store'
import type { PlanItem, Ticket } from '../types'
import TopBar from '../components/TopBar.vue'
import SteerForm from '../components/SteerForm.vue'
import Inline from '../components/Inline.vue'
import { useWhoami } from '../whoami'

const route = useRoute()
const { isAdmin } = useWhoami()
const name = computed(() => String(route.params.name))
const items = ref<PlanItem[]>([])
const tickets = ref<Ticket[]>([])
const error = ref('')
const todo = computed(() => items.value.filter((i) => i.state !== 'done'))
const done = computed(() => items.value.filter((i) => i.state === 'done'))
const recent = computed(() => done.value.filter((i) => !i.archived).reverse()) // still in PLAN.md, newest first
const archived = computed(() => done.value.filter((i) => i.archived).reverse())
// open work grouped under its PLAN.md "## " heading, in file order; per-section done counts for the progress line
const sections = computed(() => {
  const m = new Map<string, { name: string; todo: PlanItem[]; done: number; total: number }>()
  for (const it of items.value) {
    const k = it.section || 'Plan'
    if (!m.has(k)) m.set(k, { name: k, todo: [], done: 0, total: 0 })
    const s = m.get(k)!
    s.total++
    if (it.state === 'done') s.done++; else s.todo.push(it)
  }
  return [...m.values()]
})
const expanded = ref<Record<string, boolean>>({})
const itemKey = (it: PlanItem, i: number) => `${it.id || it.text.slice(0, 24)}:${i}`
const toggle = (key: string) => { expanded.value = { ...expanded.value, [key]: !expanded.value[key] } }

async function load() {
  try {
    const p = await getJSON<{ items: PlanItem[]; tickets: Ticket[] }>(projectPath(name.value, '/plan'))
    items.value = p.items; tickets.value = p.tickets; error.value = ''
  } catch (e: any) { error.value = String(e.message ?? e) }
}
onMounted(load)
connectEvents(name.value, { onopen: load, onevent: (t) => { if (t === 'plan') load() } })
</script>

<template>
  <TopBar :name="name" />
  <main class="planpage">
    <p v-if="error" class="err">{{ error }}</p>
    <section class="card">
      <h2>Plan <span class="dim">· {{ done.length }} done · {{ todo.length }} left</span></h2>
      <div v-for="s in sections" :key="s.name" class="psec" :class="{ finished: !s.todo.length }">
        <h3>{{ s.name }} <span class="dim">{{ s.done }}/{{ s.total }}</span></h3>
        <ul v-if="s.todo.length" class="items">
          <li
            v-for="(it, i) in s.todo"
            :key="itemKey(it, i)"
            :class="[it.state, { expanded: expanded[itemKey(it, i)] }]"
            :style="{ marginLeft: it.depth * 1.2 + 'rem' }"
            @click="toggle(itemKey(it, i))"
          ><span class="pid">{{ it.id }}</span><span class="ptext"><Inline :text="it.text" /> <span v-if="it.state !== 'open'" class="tag">{{ it.state }}</span></span></li>
        </ul>
      </div>
      <details v-if="recent.length" open><summary>{{ recent.length }} recently finished</summary>
        <ul class="items done"><li v-for="(it, i) in recent" :key="i"><span class="pid">{{ it.id }}</span><span class="ptext"><Inline :text="it.text" /></span></li></ul>
      </details>
      <details v-if="archived.length"><summary>Archive · {{ archived.length }} finished (PLAN-archive.md)</summary>
        <ul class="items done"><li v-for="(it, i) in archived" :key="i"><span class="pid">{{ it.id }}</span><span class="ptext"><Inline :text="it.text" /> <span v-if="it.section" class="dim">· {{ it.section }}</span></span></li></ul>
      </details>
    </section>
    <div>
      <section class="card">
        <h2>Tickets</h2>
        <ul class="tickets">
          <li v-for="t in tickets" :key="t.id" :class="t.state"><b>{{ t.id }}</b> <span class="tag">{{ t.kind }}</span> <span class="tag" :class="t.urgency">{{ t.urgency }}</span> {{ t.state }} <span class="dim">{{ t.when }}</span><p class="ttext"><Inline :text="t.text" /></p></li>
          <li v-if="!tickets.length" class="dim">no tickets</li>
        </ul>
      </section>
      <section v-if="isAdmin()" class="card"><SteerForm :name="name" /></section>
    </div>
  </main>
</template>
