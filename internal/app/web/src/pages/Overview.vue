<script setup lang="ts">
import { useRoute } from 'vue-router'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useProject } from '../store'
import { since } from '../format'
import { getJSON, post, projectPath } from '../api'
import { useWhoami } from '../whoami'
import type { Overview as OverviewState } from '../types'
import HeaderStrip from '../components/HeaderStrip.vue'
import GoalModal from '../components/GoalModal.vue'
import NowCard from '../components/NowCard.vue'
import LightCard from '../components/LightCard.vue'
import PlanCard from '../components/PlanCard.vue'
import ProofCard from '../components/ProofCard.vue'
import TicketsCard from '../components/TicketsCard.vue'
import Timeline from '../components/Timeline.vue'
import LogTail from '../components/LogTail.vue'
import MetricsCard from '../components/MetricsCard.vue'

const route = useRoute()
const name = computed(() => String(route.params.name))
const { state, connected, error, updatedAt } = useProject(name.value)
const { isAdmin } = useWhoami()
const tick = ref(Date.now())
const timer = setInterval(() => (tick.value = Date.now()), 1000)
onBeforeUnmount(() => clearInterval(timer))

const narrow = ref(false)
let mq: MediaQueryList | null = null
const onMq = () => { narrow.value = !!mq?.matches }
onMounted(() => {
  mq = window.matchMedia('(max-width: 700px)')
  onMq()
  mq.addEventListener('change', onMq)
})
onBeforeUnmount(() => mq?.removeEventListener('change', onMq))

const fresh = computed(() => since(updatedAt.value, tick.value))
const canNextGoal = computed(() => !!state.value && state.value.state !== 'running' && state.value.state !== 'waiting')

const brief = ref('')
const nextMsg = ref('')
const nextBusy = ref(false)
const goalOpen = ref(false)
async function startNext() {
  nextBusy.value = true
  nextMsg.value = ''
  try {
    const r = await post<{ message?: string }>(projectPath(name.value, '/next-goal'), { brief: brief.value })
    nextMsg.value = r.message ?? 'started'
    brief.value = ''
    state.value = await getJSON<OverviewState>(projectPath(name.value))
  } catch (e: any) {
    nextMsg.value = String(e.message ?? e)
  } finally {
    nextBusy.value = false
  }
}
</script>

<template>
  <main class="overview">
    <p v-if="error" class="err">{{ error }}</p>
    <p v-if="!state && !error" class="dim">loading…</p>
    <template v-if="state">
      <p v-if="!connected" class="warn">live updates disconnected, reconnecting…</p>
      <p v-else class="live-ago"><span class="pulse" aria-hidden="true" /> live · updated {{ fresh }}</p>
      <HeaderStrip :o="state" />
      <LightCard v-if="state.light" :o="state" :light="state.light" @show-goal="goalOpen = true" />
      <div class="cols glance-primary">
        <NowCard :now="state.now" :state="state.state" />
        <template v-if="!narrow">
          <div class="stack">
            <PlanCard v-if="!state.light" :o="state" @show-goal="goalOpen = true" />
            <ProofCard :name="name" :proof="state.proof" />
          </div>
          <TicketsCard :name="name" :tickets="state.tickets" />
        </template>
      </div>
      <details v-if="narrow" class="glance-more">
        <summary>{{ state.light ? 'Proof' : 'Plan, proof' }} &amp; tickets</summary>
        <div class="glance-stack">
          <PlanCard v-if="!state.light" :o="state" @show-goal="goalOpen = true" />
          <ProofCard :name="name" :proof="state.proof" />
          <TicketsCard :name="name" :tickets="state.tickets" />
        </div>
      </details>
      <details class="glance-more" :open="!narrow">
        <summary class="phone-only">Timeline &amp; log</summary>
        <div class="halves">
          <Timeline :name="name" :events="state.timeline" />
          <LogTail :lines="state.logTail" />
        </div>
      </details>
      <details class="glance-more" :open="!narrow">
        <summary class="phone-only">Metrics</summary>
        <MetricsCard :name="name" />
      </details>
      <section class="card goal-meta">
        <h2>Goal history
          <button type="button" class="right more text-btn" @click="goalOpen = true">show goal</button>
        </h2>
        <p v-if="state.repo" class="repo-links">
          <a :href="state.repo" target="_blank" rel="noopener">Repository</a>
          <a v-if="state.pr" :href="state.pr" target="_blank" rel="noopener">Current goal's pull request</a>
        </p>
        <ul v-if="state.goals?.length" class="goal-list">
          <li v-for="g in state.goals" :key="g.nn + '-' + g.slug">
            <span class="goal-id">{{ g.nn }}-{{ g.slug }}</span>
            <span v-if="g.finished" class="dim"> finished {{ g.finished }}</span>
            <a v-if="g.pr && g.pr !== 'none'" :href="g.pr" target="_blank" rel="noopener">PR</a>
          </li>
        </ul>
        <p v-else class="dim">No finished goals yet.</p>
        <p v-if="state.queued?.length" class="queued">
          <span class="dim">Queued (next starts when this goal's PR is merged):</span>
          <span v-for="(g, i) in state.queued" :key="'q-' + g" class="goal-id">{{ i + 1 }}. {{ g }}</span>
        </p>
        <p class="uses-row">
          <span class="dim">Uses:</span>
          <template v-if="state.uses?.length">
            <router-link v-for="u in state.uses" :key="'uses-' + u" :to="`/p/${encodeURIComponent(u)}/overview`">{{ u }}</router-link>
          </template>
          <span v-else class="dim">none</span>
        </p>
        <p class="uses-row">
          <span class="dim">Used by:</span>
          <template v-if="state.usedBy?.length">
            <router-link v-for="u in state.usedBy" :key="'usedby-' + u" :to="`/p/${encodeURIComponent(u)}/overview`">{{ u }}</router-link>
          </template>
          <span v-else class="dim">none</span>
        </p>
        <form v-if="isAdmin() && canNextGoal" class="next-goal" @submit.prevent="startNext">
          <h3>Start next goal</h3>
          <p class="dim">Archives the current goal under goals/ and starts the loop on a new brief. Stop the loop first.</p>
          <textarea v-model="brief" rows="4" required minlength="20" maxlength="16000" placeholder="What to build next, stack, and what done looks like"></textarea>
          <button class="btn" :disabled="nextBusy || brief.trim().length < 20">Start next goal</button>
          <p v-if="nextMsg" class="dim">{{ nextMsg }}</p>
        </form>
      </section>
      <p v-if="narrow" class="dim glance-hint">Loop start/stop lives under <router-link :to="`/p/${encodeURIComponent(name)}/settings`">Settings</router-link>.</p>
      <GoalModal :name="name" :open="goalOpen" @close="goalOpen = false" />
    </template>
  </main>
</template>
