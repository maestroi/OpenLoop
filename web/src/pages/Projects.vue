<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { getJSON } from '../api'
import { useWhoami } from '../whoami'
import ProjectCard, { type ProjectRow } from '../components/ProjectCard.vue'
import NewProject from '../components/NewProject.vue'

const { isAdmin } = useWhoami()
const rows = ref<ProjectRow[]>([])
const models = ref<string[]>([])
const msg = ref('')
const bad = ref(false)
let timer: ReturnType<typeof setInterval>

const load = async () => { rows.value = (await getJSON<ProjectRow[]>('/api/projects').catch(() => null)) ?? rows.value }
const say = (t: string, b: boolean) => { msg.value = t; bad.value = b }
onMounted(async () => {
  load()
  timer = setInterval(load, 5000) // the card's state and now line; each project's own page streams
  models.value = (await getJSON<string[] | null>('/api/models').catch(() => null)) ?? []
})
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <header class="topbar"><span class="brand">◯ OpenLoop</span><span class="proj">Projects</span><a href="/logout" class="signout">sign out</a></header>
  <main class="projects">
    <p v-if="msg" class="msg" :class="{ bad }">{{ msg }}</p>
    <div class="pgrid">
      <ProjectCard v-for="p in rows" :key="p.name" :p="p" :models="models" @changed="load" @message="say" />
    </div>
    <p v-if="!rows.length" class="dim">no projects yet</p>
    <NewProject v-if="isAdmin()" :models="models" @created="load" @message="say" />
  </main>
</template>
