<script setup lang="ts">
import { computed, ref } from 'vue'
import { post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{ name: string; initialKind?: string }>()
const { isAdmin } = useWhoami()
const kind = ref(props.initialKind ?? 'add')
const urgency = ref('normal')
const incId = ref('')
const text = ref('')
const msg = ref('')
const busy = ref(false)
const isTicket = computed(() => ['bug', 'feature', 'goal'].includes(kind.value))
const needsId = computed(() => ['hint', 'skip'].includes(kind.value))

async function submit() {
  busy.value = true
  msg.value = ''
  try {
    // the server reads a ticket's urgency from `id`
    const r = await post<{ message?: string }>(projectPath(props.name, '/inbox'), {
      kind: kind.value, id: isTicket.value ? urgency.value : needsId.value ? incId.value : '', text: kind.value === 'skip' ? '' : text.value,
    })
    msg.value = r.message ?? 'sent'
    text.value = ''
  } catch (e: any) {
    msg.value = String(e.message ?? e)
  } finally { busy.value = false }
}
</script>

<template>
  <form v-if="isAdmin()" class="steer" @submit.prevent="submit">
    <h3>Steer</h3>
    <select v-model="kind" class="kind">
      <option value="add">add an increment</option><option value="hint">hint for an increment</option><option value="skip">skip an increment</option>
      <option value="bug">bug ticket</option><option value="feature">feature ticket</option><option value="goal">goal change</option>
    </select>
    <select v-if="isTicket" v-model="urgency" class="urgency"><option>low</option><option>normal</option><option>urgent</option></select>
    <input v-if="needsId" v-model="incId" class="incid" placeholder="increment id, e.g. P14b.2" />
    <textarea v-if="kind !== 'skip'" v-model="text" rows="4" placeholder="text"></textarea>
    <button class="btn" :disabled="busy">send</button>
    <p v-if="msg" class="dim">{{ msg }}</p>
  </form>
</template>
