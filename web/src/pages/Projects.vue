<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { getJSON } from '../api'
import { useWhoami } from '../whoami'
import ProjectCard, { type ProjectRow } from '../components/ProjectCard.vue'
import NewProject from '../components/NewProject.vue'
import GlobalBar from '../components/GlobalBar.vue'

const { role, isAdmin } = useWhoami()
const route = useRoute()
const router = useRouter()
const rows = ref<ProjectRow[]>([])
const models = ref<string[]>([])
const msg = ref('')
const bad = ref(false)
const creating = ref(false)
const panel = ref<HTMLElement | null>(null)
let timer: ReturnType<typeof setInterval>

const load = async () => { rows.value = (await getJSON<ProjectRow[]>('/api/projects').catch(() => null)) ?? rows.value }
const say = (t: string, b: boolean) => { msg.value = t; bad.value = b }

const openCreate = async () => {
  msg.value = ''
  creating.value = true
  await nextTick()
  panel.value?.focus()
}
const closeCreate = () => {
  creating.value = false
  if (route.hash === '#new') router.replace({ path: '/projects', hash: '' })
}
const onCreated = () => { load(); closeCreate() }

// whoami is async: open create once both hash and admin role are known
watch([() => route.hash, role], async () => {
  if (route.hash === '#new' && isAdmin()) await openCreate()
}, { immediate: true })

onMounted(async () => {
  load()
  timer = setInterval(load, 5000) // the card's state and now line; each project's own page streams
  models.value = (await getJSON<string[] | null>('/api/models').catch(() => null)) ?? []
})
onBeforeUnmount(() => clearInterval(timer))

const empty = computed(() => !rows.value.length)
</script>

<template>
  <GlobalBar />
  <main class="projects">
    <header class="plist-head">
      <h1>Projects</h1>
      <button v-if="isAdmin()" type="button" class="btn" @click="openCreate">New project</button>
    </header>
    <p v-if="msg" class="msg" :class="{ bad }">{{ msg }}</p>
    <div class="pgrid">
      <ProjectCard v-for="p in rows" :key="p.name" :p="p" :models="models" @changed="load" @message="say" />
    </div>
    <p v-if="empty" class="dim empty">No projects yet.<template v-if="isAdmin()"> Create one to start a loop.</template></p>

    <dialog v-if="isAdmin() && creating" class="create-dlg" open @keydown.escape.prevent="closeCreate">
      <div class="create-scrim" @click="closeCreate" />
      <div ref="panel" class="create-panel card" role="dialog" aria-modal="true" aria-labelledby="create-title" tabindex="-1">
        <div class="create-head">
          <h2 id="create-title">New project</h2>
          <button type="button" class="btn ghost" @click="closeCreate" aria-label="Close">Close</button>
        </div>
        <p v-if="bad && msg" class="err" role="alert">{{ msg }}</p>
        <NewProject :models="models" @created="onCreated" @message="say" />
      </div>
    </dialog>
  </main>
</template>
