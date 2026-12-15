<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getJSON } from '../api'
import { useWhoami } from '../whoami'
import GlobalBar from './GlobalBar.vue'

defineProps<{ name: string }>()
const pages = ['overview', 'proof', 'logs', 'plan', 'operator', 'files', 'settings']
const route = useRoute()
const router = useRouter()
const { isAdmin } = useWhoami()
const projects = ref<{ name: string; state: string }[]>([])
const menu = ref(false)
const page = computed(() => String(route.path.split('/')[3] || 'overview'))

onMounted(async () => { try { projects.value = await getJSON('/api/projects') } catch { /* switcher stays a label */ } })

function go(n: string) {
  router.push(`/p/${encodeURIComponent(n)}/${page.value}`)
}
function close() { menu.value = false }

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') menu.value = false
}
onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <GlobalBar class="desk-only" />
  <header class="topbar project">
    <router-link to="/projects" class="brand phone-only" @click="close">◯</router-link>
    <select v-if="projects.length > 1" class="projsel" :value="name" @change="go(($event.target as HTMLSelectElement).value)">
      <option v-for="p in projects" :key="p.name" :value="p.name">{{ p.state === 'running' ? '● ' : '○ ' }}{{ p.name }}</option>
    </select>
    <span v-else class="proj">{{ name }}</span>
    <nav class="desk-only">
      <router-link v-for="p in pages" :key="p" :to="`/p/${encodeURIComponent(name)}/${p}`" active-class="on">{{ p }}</router-link>
    </nav>
    <button type="button" class="btn ghost menu-btn phone-only" :aria-expanded="menu" aria-controls="phone-nav" @click="menu = !menu">{{ menu ? 'close' : 'menu' }}</button>
  </header>
  <div v-if="menu" class="phone-scrim phone-only" @click="close" />
  <nav v-if="menu" id="phone-nav" class="phone-nav phone-only" @click="close">
    <router-link v-for="p in pages" :key="p" :to="`/p/${encodeURIComponent(name)}/${p}`" active-class="on">{{ p }}</router-link>
    <hr />
    <router-link to="/projects">All projects</router-link>
    <router-link v-if="isAdmin()" :to="{ path: '/projects', hash: '#new' }">New project</router-link>
    <a href="/logout">Sign out</a>
  </nav>
</template>
