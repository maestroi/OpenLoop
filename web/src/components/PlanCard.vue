<script setup lang="ts">
import type { Overview } from '../types'
defineProps<{ o: Overview }>()
</script>

<template>
  <section class="card plan">
    <h2>Plan <router-link class="right more" :to="`/p/${encodeURIComponent(o.name)}/plan`">full plan ▸</router-link></h2>
    <p class="dim">{{ o.done }} done · {{ o.open }} open · {{ o.blocked }} blocked</p>
    <ol class="next">
      <li v-for="(it, i) in o.next" :key="i" class="clamp1" :title="it.text"><b v-if="it.id">{{ it.id }}</b> {{ it.text }}</li>
      <li v-if="!o.next.length" class="dim">nothing open</li>
    </ol>
  </section>
</template>
