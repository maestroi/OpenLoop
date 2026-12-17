<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getJSON } from '../api'
import TicketForm from './TicketForm.vue'

const props = defineProps<{ name: string; draft: string }>()
defineEmits<{ close: []; sent: [project:string] }>()
const projects = ref<{name:string}[]>([])
const target = ref(props.name)
const error = ref('')
onMounted(async () => {
  if (props.name) return
  try {
    projects.value = await getJSON('/api/projects')
    if (!projects.value.length) error.value = 'Create a project first.'
  } catch { error.value = 'Unable to load projects.' }
})
</script>
<template>
  <div class="ticket-review">
    <button class="btn ghost" @click="$emit('close')">Cancel</button>
    <strong>Review ticket</strong>
    <p v-if="error">{{ error }}</p>
    <select v-if="!name" v-model="target" aria-label="Target project">
      <option value="" disabled>Choose a project</option>
      <option v-for="p in projects" :key="p.name">{{ p.name }}</option>
    </select>
    <template v-if="target">
      <p>Filing adds this to the {{ target }} worker inbox and can start a stopped worker.</p>
      <p v-if="draft.length>4000" class="warn">Only the first 4,000 characters are included. Review the ending before filing.</p>
      <TicketForm :name="target" :draft="draft.slice(0,4000)" @sent="$emit('sent',target)"/>
    </template>
  </div>
</template>
<style scoped>
.ticket-review { padding:16px; background:var(--card); border:1px solid var(--line); border-radius:14px; max-height:55dvh; overflow:auto }
.ticket-review > button { float:right; margin:0 }
.ticket-review > select { display:block; margin-top:12px; padding:8px }
</style>
