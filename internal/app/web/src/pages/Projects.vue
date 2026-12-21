<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getJSON } from '../api'
import { useWhoami } from '../whoami'
import ProjectCard, { type ProjectRow } from '../components/ProjectCard.vue'

const { isAdmin } = useWhoami()
const route = useRoute()
const router = useRouter()
const rows = ref<ProjectRow[]>([])
const models = ref<string[]>([])
const msg = ref('')
const bad = ref(false)
let timer: ReturnType<typeof setInterval>

const loaded = ref(false)
const loadError = ref('')
const load = async () => {
  try { rows.value = (await getJSON<ProjectRow[] | null>('/api/projects')) ?? []; loaded.value = true; loadError.value = '' } catch (e: any) { loadError.value = String(e.message || e) }
}
const say = (t: string, b: boolean) => { msg.value = t; bad.value = b }

// Keep existing bookmarks working.
watch(() => route.hash, hash => {
  if (hash === '#new') router.replace('/projects/new')
}, { immediate: true })

onMounted(async () => {
  load()
  timer = setInterval(load, 5000) // the card's state and now line; each project's own page streams
  models.value = (await getJSON<string[] | null>('/api/models').catch(() => null)) ?? []
})
onBeforeUnmount(() => clearInterval(timer))

const empty = computed(() => loaded.value && !rows.value.length)
</script>

<template>
  <main class="projects">
    <header class="plist-head">
      <h1>Projects</h1>
      <button v-if="isAdmin()" type="button" class="btn" @click="router.push('/projects/new')">New project</button>
    </header>
    <p v-if="msg" class="msg" :class="{ bad }">{{ msg }}</p>
    <p v-if="loadError" class="msg bad" role="alert">Could not load the projects: {{ loadError }}. {{ loaded ? 'Showing the last known state; retrying.' : 'Retrying.' }}</p>
    <div class="pgrid">
      <ProjectCard v-for="p in rows" :key="p.name" :p="p" :models="models" @changed="load" @message="say" />
    </div>
    <p v-if="empty" class="dim empty">No projects yet.<template v-if="isAdmin()"> Create one to start a loop.</template></p>
  </main>
</template>
