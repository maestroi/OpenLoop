<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getJSON, post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{ name: string; page?: boolean }>()
const { isAdmin } = useWhoami()

const ready = ref(false)
const today = ref(0)
const max = ref(0)
const text = ref('')
const answer = ref('')
const msg = ref('')
const busy = ref(false)
const hintId = ref('')
const inboxMsg = ref('')

onMounted(async () => {
  try {
    const s = await getJSON<{ operator?: { token: boolean; today: number; max: number } }>(projectPath(props.name, '/settings'))
    ready.value = !!s.operator?.token
    today.value = s.operator?.today ?? 0
    max.value = s.operator?.max ?? 0
  } catch { /* settings may 404 for viewers without project */ }
})

async function ask(kind: string) {
  busy.value = true
  msg.value = ''
  answer.value = ''
  inboxMsg.value = ''
  try {
    const r = await post<{ answer?: string; today?: number; max?: number; message?: string }>(
      projectPath(props.name, '/operator'),
      { kind, text: text.value },
    )
    answer.value = r.answer ?? ''
    if (typeof r.today === 'number') today.value = r.today
    if (typeof r.max === 'number') max.value = r.max
    if (!answer.value) msg.value = r.message ?? 'no answer'
  } catch (e: any) {
    msg.value = String(e.message ?? e)
  } finally {
    busy.value = false
  }
}

async function sendHint() {
  if (!answer.value.trim()) return
  inboxMsg.value = ''
  try {
    const r = await post<{ message?: string }>(projectPath(props.name, '/inbox'), {
      kind: 'hint',
      id: hintId.value.trim(),
      text: answer.value.trim().slice(0, 4000),
    })
    inboxMsg.value = r.message ?? 'queued'
  } catch (e: any) {
    inboxMsg.value = String(e.message ?? e)
  }
}

async function sendGoalTicket() {
  if (!answer.value.trim()) return
  inboxMsg.value = ''
  try {
    const r = await post<{ message?: string }>(projectPath(props.name, '/inbox'), {
      kind: 'goal',
      id: '',
      text: answer.value.trim().slice(0, 4000),
    })
    inboxMsg.value = r.message ?? 'queued'
  } catch (e: any) {
    inboxMsg.value = String(e.message ?? e)
  }
}
</script>

<template>
  <section v-if="isAdmin()" class="card operator" :class="{ page: page }">
    <h2>Claude operator</h2>
    <p class="dim">Ask Claude (your subscription) to diagnose a stuck loop, refine project setup, or suggest harness improvements. This legacy action can commit an intervention note on a clean checkout.</p>
    <p v-if="!ready" class="dim">Not ready: Claude Code is not signed in for the service user. See Settings.</p>
    <template v-else>
      <p class="dim">{{ today }}/{{ max }} calls today</p>
      <div class="op-actions">
        <button type="button" class="btn ghost" :disabled="busy" @click="ask('stuck')">Why stuck?</button>
        <button type="button" class="btn ghost" :disabled="busy" @click="ask('setup')">Help set up</button>
        <button type="button" class="btn ghost" :disabled="busy" @click="ask('harness')">Harness ideas</button>
      </div>
      <textarea v-model="text" :rows="page ? 6 : 3" maxlength="4000" placeholder="Optional follow-up or free-form question" :disabled="busy" />
      <button type="button" class="btn" :disabled="busy || !text.trim()" @click="ask('')">Ask</button>
      <span v-if="busy" class="dim"> thinking…</span>
      <p v-if="msg" class="err">{{ msg }}</p>
      <pre v-if="answer" class="op-answer">{{ answer }}</pre>
      <div v-if="answer" class="op-inbox">
        <input v-model="hintId" class="incid" placeholder="increment id for hint, e.g. P14b.2" />
        <button type="button" class="btn ghost" :disabled="!hintId.trim()" @click="sendHint">Queue as inbox hint</button>
        <button type="button" class="btn ghost" @click="sendGoalTicket">Queue as goal ticket</button>
        <p v-if="inboxMsg" class="dim">{{ inboxMsg }}</p>
      </div>
    </template>
  </section>
  <section v-else class="card operator">
    <h2>Claude operator</h2>
    <p class="dim">Admin only.</p>
  </section>
</template>
