<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getJSON, post } from '../api'
import { useWhoami } from '../whoami'
import Markdown from '../components/Markdown.vue'

const { isAdmin, role } = useWhoami()
const text = ref('')
const draft = ref('')
const editing = ref(false)
const msg = ref('')
const busy = ref(false)
onMounted(async () => {
  try { text.value = (await getJSON<{text:string}>('/api/workspace/ideas')).text } catch (e: any) { msg.value = String(e.message ?? e) }
})
function edit() { draft.value = text.value; editing.value = true; msg.value = '' }
async function save() {
  busy.value = true
  try {
    msg.value = (await post<{message:string}>('/api/workspace/ideas', {text: draft.value})).message
    text.value = draft.value
    editing.value = false
  } catch (e: any) { msg.value = String(e.message ?? e) } finally { busy.value = false }
}
</script>

<template>
  <main class="setup">
    <template v-if="isAdmin()">
      <h1>Ideas</h1>
      <p class="dim">Parked projects: not started yet. Refine one into a goal, then create it as a project.</p>
      <p v-if="msg" role="status">{{ msg }}</p>
      <form v-if="editing" class="steer" @submit.prevent="save">
        <textarea v-model="draft" rows="20" placeholder="- Game Boy CPU: run Blargg's cpu_instrs"></textarea>
        <button class="btn" :disabled="busy">save</button>
        <button type="button" class="btn" @click="editing=false">cancel</button>
      </form>
      <template v-else>
        <Markdown v-if="text.trim()" :src="text"/>
        <p v-else class="dim">No ideas parked yet.</p>
        <button class="btn" @click="edit">edit</button>
      </template>
    </template>
    <p v-else-if="role">Only administrators can see the idea backlog.</p>
  </main>
</template>
