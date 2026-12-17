<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useWhoami } from '../whoami'
import { getJSON } from '../api'
import NewProject from '../components/NewProject.vue'

const {isAdmin,role} = useWhoami()
const brief = typeof history.state?.goalDraft === 'string' ? history.state.goalDraft : ''
const models = ref<string[]>([])
const message = ref('')
const created = ref(false)
onMounted(async () => { models.value = await getJSON<string[]>('/api/models').catch(() => []) ?? [] })
</script>
<template>
  <main class="setup">
    <template v-if="isAdmin()">
      <h1>{{ created ? 'Project setup' : 'New project' }}</h1>
      <p v-if="message" role="status" :class="{err:!created}">{{ message }}</p>
      <router-link v-if="created" to="/projects">View projects →</router-link>
      <router-link v-if="!created && !brief" to="/operator">Help me draft a goal in Workspace chat →</router-link>
      <NewProject v-if="!created" :initial-brief="brief" :models="models" @created="created=true" @message="message=$event"/>
    </template>
    <p v-else-if="role">Only administrators can create projects.</p>
  </main>
</template>
