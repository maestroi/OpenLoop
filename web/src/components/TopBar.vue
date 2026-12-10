<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getJSON } from '../api'

defineProps<{ name: string }>()
const pages = ['overview', 'proof', 'logs', 'plan', 'files', 'settings']
const route = useRoute()
const router = useRouter()
const projects = ref<{ name: string; state: string }[]>([])
onMounted(async () => { try { projects.value = await getJSON('/api/projects') } catch { /* switcher stays a label */ } })
// switch project but stay on the same page (overview, logs, ...)
function go(n: string) {
  const page = String(route.path.split('/')[3] || 'overview')
  router.push(`/p/${encodeURIComponent(n)}/${page}`)
}
</script>

<template>
  <header class="topbar">
    <router-link to="/projects" class="brand">◯ OpenLoop</router-link>
    <select v-if="projects.length > 1" class="projsel" :value="name" @change="go(($event.target as HTMLSelectElement).value)">
      <option v-for="p in projects" :key="p.name" :value="p.name">{{ p.state === 'running' ? '● ' : '○ ' }}{{ p.name }}</option>
    </select>
    <span v-else class="proj">{{ name }}</span>
    <nav>
      <router-link v-for="p in pages" :key="p" :to="`/p/${encodeURIComponent(name)}/${p}`" active-class="on">{{ p }}</router-link>
    </nav>
  </header>
</template>
