<script setup lang="ts">
defineProps<{ name: string }>()
const pages = ['overview', 'proof', 'logs', 'plan', 'files', 'settings']
</script>

<template>
  <header class="topbar">
    <router-link to="/projects" class="brand">◯ OpenLoop</router-link>
    <span class="proj">{{ name }}</span>
    <nav>
      <router-link v-for="p in pages" :key="p" :to="`/p/${encodeURIComponent(name)}/${p}`" active-class="on">{{ p }}</router-link>
    </nav>
  </header>
</template>
