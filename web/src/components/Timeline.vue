<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import type { TimelineEvent } from '../types'
import { ago, clock } from '../format'
defineProps<{ name: string; events: TimelineEvent[] }>()
const tick = ref(Date.now())
const timer = setInterval(() => (tick.value = Date.now()), 15000)
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <section class="card timeline">
    <h2>Timeline</h2>
    <ul>
      <li v-for="(e, i) in events" :key="e.time + e.kind + i" :class="e.kind">
        <time :title="e.time">{{ clock(e.time) }}</time> <span class="ago">{{ ago(e.time, tick) }}</span> <span class="kind">{{ e.kind }}</span> {{ e.text }}
        <router-link v-if="e.session" :to="{ path: `/p/${encodeURIComponent(name)}/logs`, query: { session: e.session } }" class="sess">transcript</router-link>
      </li>
      <li v-if="!events.length" class="dim">nothing yet</li>
    </ul>
  </section>
</template>
