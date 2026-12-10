<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Ticket } from '../types'
import Inline from './Inline.vue'
import SteerForm from './SteerForm.vue'
import { useWhoami } from '../whoami'

const props = defineProps<{ name: string; tickets: Ticket[] }>()
const { isAdmin } = useWhoami()
const open = ref(false)
// open and planned first (urgent on top), closed last
const rank = (t: Ticket) => (t.state === 'closed' ? 2 : 0) + (t.urgency === 'urgent' ? 0 : t.urgency === 'normal' ? 0.3 : 0.6)
const sorted = computed(() => [...props.tickets].sort((a, b) => rank(a) - rank(b)))
const openCount = computed(() => props.tickets.filter((t) => t.state !== 'closed').length)
</script>

<template>
  <section class="card ticketscard">
    <h2>Tickets <span class="dim">· {{ openCount }} open</span>
      <button v-if="isAdmin()" class="btn small right" @click="open = !open">{{ open ? 'close' : '+ new ticket' }}</button></h2>
    <SteerForm v-if="open" :name="name" initial-kind="bug" />
    <ul class="tickets">
      <li v-for="t in sorted" :key="t.id" :class="t.state">
        <b>{{ t.id }}</b> <span class="tag">{{ t.kind }}</span> <span class="tag" :class="t.urgency">{{ t.urgency }}</span>
        <span class="dim">{{ t.state }} · {{ t.when }}</span>
        <div class="clamp2" :title="t.text"><Inline :text="t.text" /></div>
      </li>
      <li v-if="!tickets.length" class="dim">no tickets: file a bug, feature or goal change and the lead places it in the plan</li>
    </ul>
  </section>
</template>
