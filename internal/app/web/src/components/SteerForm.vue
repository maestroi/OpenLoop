<script setup lang="ts">
import { computed, ref } from 'vue'
import { post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{ name: string; initialKind?: string }>()
const { isAdmin } = useWhoami()
const kind = ref(props.initialKind && ['add', 'hint', 'skip'].includes(props.initialKind) ? props.initialKind : 'add')
const incId = ref('')
const text = ref('')
const msg = ref('')
const busy = ref(false)
const needsId = computed(() => ['hint', 'skip'].includes(kind.value))

async function submit() {
  busy.value = true
  msg.value = ''
  try {
    const r = await post<{ message?: string }>(projectPath(props.name, '/inbox'), {
      kind: kind.value, id: needsId.value ? incId.value : '', text: kind.value === 'skip' ? '' : text.value,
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
      <option value="add">add an increment</option>
      <option value="hint">hint for an increment</option>
      <option value="skip">skip an increment</option>
    </select>
    <input v-if="needsId" v-model="incId" class="incid" placeholder="increment id, e.g. M3a-2c" />
    <textarea v-if="kind !== 'skip'" v-model="text" rows="4" placeholder="text"></textarea>
    <button class="btn" :disabled="busy">send</button>
    <p v-if="msg" class="dim">{{ msg }}</p>
  </form>
</template>
