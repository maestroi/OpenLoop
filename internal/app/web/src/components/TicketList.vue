<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Ticket } from '../types'
import Inline from './Inline.vue'
import TicketForm from './TicketForm.vue'
import { post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{
  name: string
  tickets: Ticket[]
  mode: 'compact' | 'full'
}>()

const { isAdmin } = useWhoami()
const showForm = ref(false)
const expanded = ref<Record<string, boolean>>({})
const actionFor = ref<string | null>(null)
const noteText = ref('')
const urgencyPick = ref('normal')
const wontText = ref('')
const msg = ref('')
const busy = ref(false)

const closed = (s: string) => s === 'done' || s === 'wontfix'
const rank = (t: Ticket) => (closed(t.state) ? 2 : 0) + (t.urgency === 'urgent' ? 0 : t.urgency === 'normal' ? 0.3 : 0.6)

const visible = computed(() => {
  const list = props.mode === 'compact'
    ? props.tickets.filter((t) => !closed(t.state))
    : [...props.tickets]
  return list.sort((a, b) => rank(a) - rank(b))
})
const openCount = computed(() => props.tickets.filter((t) => !closed(t.state)).length)
const closedCount = computed(() => props.tickets.filter((t) => closed(t.state)).length)

function toggle(id: string) {
  expanded.value = { ...expanded.value, [id]: !expanded.value[id] }
}

function openAction(id: string, which: string) {
  actionFor.value = actionFor.value === id + ':' + which ? null : id + ':' + which
  noteText.value = ''
  wontText.value = ''
  urgencyPick.value = props.tickets.find((t) => t.id === id)?.urgency || 'normal'
  msg.value = ''
}

async function send(kind: string, id: string, text: string) {
  busy.value = true
  msg.value = ''
  try {
    const r = await post<{ message?: string }>(projectPath(props.name, '/inbox'), { kind, id, text })
    msg.value = r.message ?? 'queued'
    actionFor.value = null
    noteText.value = ''
    wontText.value = ''
  } catch (e: any) {
    msg.value = String(e.message ?? e)
  } finally { busy.value = false }
}

function onPlanChip(id: string, ev: Event) {
  ev.stopPropagation()
  const el = document.querySelector(`[data-plan-id="${CSS.escape(id)}"]`)
  if (el) {
    el.scrollIntoView({ behavior: 'smooth', block: 'center' })
    el.classList.add('flash')
    setTimeout(() => el.classList.remove('flash'), 1200)
  }
}
</script>

<template>
  <section class="card ticket-list" :class="mode">
    <h2>Tickets <span class="dim">· {{ openCount }} open</span>
      <button v-if="isAdmin()" class="btn small right" type="button" @click="showForm = !showForm">{{ showForm ? 'close' : '+ new ticket' }}</button>
    </h2>
    <TicketForm v-if="showForm" :name="name" @sent="(m) => { showForm = false; msg = m }" />
    <p v-if="msg" class="dim" role="status">{{ msg }}</p>
    <ul class="tickets">
      <li v-for="t in visible" :key="t.id" :class="[t.state, { open: expanded[t.id] }]">
        <button type="button" class="ticket-head" @click="toggle(t.id)">
          <b>{{ t.id }}</b>
          <span class="tag">{{ t.kind }}</span>
          <span class="tag" :class="t.urgency">{{ t.urgency }}</span>
          <span class="dim">{{ t.state }} · {{ t.when }}</span>
        </button>
        <div v-if="t.planIds?.length" class="plan-ids">
          <button
            v-for="pid in t.planIds"
            :key="pid"
            type="button"
            class="tag plan-chip"
            @click="onPlanChip(pid, $event)"
          >{{ pid }}</button>
        </div>
        <div class="ttext" :class="{ clamp2: mode === 'compact' && !expanded[t.id] }">
          <Inline :text="t.text" />
        </div>
        <div v-if="isAdmin() && !closed(t.state)" class="ticket-actions">
          <button type="button" class="btn small" :disabled="busy" @click="openAction(t.id, 'note')">note</button>
          <button type="button" class="btn small" :disabled="busy" @click="openAction(t.id, 'urgency')">urgency</button>
          <button type="button" class="btn small" :disabled="busy" @click="openAction(t.id, 'wontfix')">wontfix</button>
        </div>
        <div v-if="actionFor === t.id + ':note'" class="ticket-action-form">
          <textarea v-model="noteText" rows="2" placeholder="add a note"></textarea>
          <button type="button" class="btn small" :disabled="busy || !noteText.trim()" @click="send('note', t.id, noteText)">queue note</button>
        </div>
        <div v-if="actionFor === t.id + ':urgency'" class="ticket-action-form row">
          <select v-model="urgencyPick">
            <option>low</option><option>normal</option><option>urgent</option>
          </select>
          <button type="button" class="btn small" :disabled="busy" @click="send('urgency', t.id, urgencyPick)">queue urgency</button>
        </div>
        <div v-if="actionFor === t.id + ':wontfix'" class="ticket-action-form">
          <textarea v-model="wontText" rows="2" placeholder="why not"></textarea>
          <button type="button" class="btn small" :disabled="busy || !wontText.trim()" @click="send('wontfix', t.id, wontText)">queue wontfix</button>
        </div>
      </li>
      <li v-if="!visible.length" class="dim">
        <template v-if="mode === 'compact' && closedCount">no open tickets</template>
        <template v-else>no tickets: file a bug, feature or goal change and the lead places it in the plan</template>
      </li>
    </ul>
    <p v-if="mode === 'compact' && closedCount" class="dim ticket-more">
      <router-link :to="`/p/${encodeURIComponent(name)}/plan`">{{ closedCount }} closed on Plan</router-link>
    </p>
  </section>
</template>
