<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON, projectPath } from '../api'
import { connectEvents } from '../store'
import type { PlanItem, Ticket } from '../types'
import TopBar from '../components/TopBar.vue'
import SteerForm from '../components/SteerForm.vue'
import { useWhoami } from '../whoami'

const route = useRoute()
const { isAdmin } = useWhoami()
const name = computed(() => String(route.params.name))
const items = ref<PlanItem[]>([])
const tickets = ref<Ticket[]>([])
const error = ref('')
const todo = computed(() => items.value.filter((i) => i.state !== 'done'))
const done = computed(() => items.value.filter((i) => i.state === 'done'))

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
      <h2>Plan</h2>
      <ul class="items">
        <li v-for="(it, i) in todo" :key="i" :class="it.state" :style="{ marginLeft: it.depth * 1.2 + 'rem' }"><b v-if="it.id">{{ it.id }}</b> {{ it.text }} <span v-if="it.state !== 'open'" class="tag">{{ it.state }}</span></li>
      </ul>
      <details v-if="done.length"><summary>{{ done.length }} finished</summary>
        <ul class="items done"><li v-for="(it, i) in done" :key="i" :style="{ marginLeft: it.depth * 1.2 + 'rem' }"><b v-if="it.id">{{ it.id }}</b> {{ it.text }}</li></ul>
      </details>
    </section>
    <div>
      <section class="card">
        <h2>Tickets</h2>
        <ul class="tickets">
          <li v-for="t in tickets" :key="t.id" :class="t.state"><b>{{ t.id }}</b> <span class="tag">{{ t.kind }}</span> <span class="tag" :class="t.urgency">{{ t.urgency }}</span> {{ t.state }} <span class="dim">{{ t.when }}</span><pre>{{ t.text }}</pre></li>
          <li v-if="!tickets.length" class="dim">no tickets</li>
        </ul>
      </section>
      <section v-if="isAdmin()" class="card"><SteerForm :name="name" /></section>
    </div>
  </main>
</template>
