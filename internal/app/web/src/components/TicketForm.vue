<script setup lang="ts">
import { ref } from 'vue'
import { post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{ name: string; draft?: string }>()
const emit = defineEmits<{ sent: [message: string] }>()
const { isAdmin } = useWhoami()
const kind = ref('bug')
const urgency = ref('normal')
const text = ref(props.draft ?? '')
const msg = ref('')
const busy = ref(false)

async function submit() {
  busy.value = true
  msg.value = ''
  try {
    const r = await post<{ message?: string }>(projectPath(props.name, '/inbox'), {
      kind: kind.value, id: urgency.value, text: text.value,
    })
    msg.value = r.message ?? 'sent'
    text.value = ''
    emit('sent', msg.value) // the list closes this form, so it shows the message
  } catch (e: any) {
    msg.value = String(e.message ?? e)
  } finally { busy.value = false }
}
</script>

<template>
  <form v-if="isAdmin()" class="ticket-form" @submit.prevent="submit">
    <select v-model="kind" class="kind" aria-label="ticket kind">
      <option value="bug">bug</option>
      <option value="feature">feature</option>
      <option value="goal">goal change</option>
    </select>
    <select v-model="urgency" class="urgency" aria-label="urgency">
      <option>low</option><option>normal</option><option>urgent</option>
    </select>
    <textarea v-model="text" rows="3" maxlength="4000" placeholder="what should change" required></textarea>
    <button class="btn" :disabled="busy || !text.trim()">file ticket</button>
    <p v-if="msg" class="dim">{{ msg }}</p>
  </form>
</template>
