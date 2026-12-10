<script setup lang="ts">
import type { Overview } from '../types'
defineProps<{ o: Overview }>()
</script>

<template>
  <section class="card plan">
    <h2>Plan</h2>
    <p class="dim">{{ o.done }} done · {{ o.open }} open · {{ o.blocked }} blocked</p>
    <ol class="next">
      <li v-for="(it, i) in o.next" :key="i" class="clamp2" :title="it.text"><b v-if="it.id">{{ it.id }}</b> {{ it.text }}</li>
      <li v-if="!o.next.length" class="dim">nothing open</li>
    </ol>
    <h3>Tickets</h3>
    <ul class="tickets">
      <li v-for="t in o.tickets" :key="t.id" :class="t.state">
        <b>{{ t.id }}</b> <span class="tag">{{ t.kind }}</span> <span class="tag" :class="t.urgency">{{ t.urgency }}</span> {{ t.state }}
        <div class="dim">{{ t.text }}</div>
      </li>
      <li v-if="!o.tickets.length" class="dim">no tickets</li>
    </ul>
    <router-link class="btn" :to="`/p/${encodeURIComponent(o.name)}/plan`">new ticket</router-link>
  </section>
</template>
