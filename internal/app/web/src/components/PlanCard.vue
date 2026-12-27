<script setup lang="ts">
import type { Overview } from '../types'
defineProps<{ o: Overview }>()
defineEmits<{ 'show-goal': [] }>()
</script>

<template>
  <section class="card plan">
    <h2>Plan
      <span class="right more">
        <button type="button" class="text-btn" @click="$emit('show-goal')">goal</button>
        ·
        <router-link :to="`/p/${encodeURIComponent(o.name)}/plan`">full plan ▸</router-link>
      </span>
    </h2>
    <p v-if="o.mode?.why" class="dim">{{ o.mode.why }}</p>
    <p class="dim">{{ o.done }} done · {{ o.open }} open · {{ o.blocked }} blocked</p>
    <ol class="next">
      <li v-for="(it, i) in o.next" :key="i" class="clamp1" :title="it.text"><b v-if="it.id">{{ it.id }}</b> {{ it.text }}</li>
      <li v-if="!o.next.length" class="dim">nothing open</li>
    </ol>
  </section>
</template>
