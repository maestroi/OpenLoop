<script setup lang="ts">
import { useRoute } from 'vue-router'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useProject } from '../store'
import { since } from '../format'
import TopBar from '../components/TopBar.vue'
import HeaderStrip from '../components/HeaderStrip.vue'
import NowCard from '../components/NowCard.vue'
import PlanCard from '../components/PlanCard.vue'
import ProofCard from '../components/ProofCard.vue'
import TicketsCard from '../components/TicketsCard.vue'
import Timeline from '../components/Timeline.vue'
import LogTail from '../components/LogTail.vue'
import MetricsCard from '../components/MetricsCard.vue'

const route = useRoute()
const name = computed(() => String(route.params.name))
const { state, connected, error, updatedAt } = useProject(name.value)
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
</script>

<template>
  <TopBar :name="name" />
  <main class="overview">
    <p v-if="error" class="err">{{ error }}</p>
    <p v-if="!state && !error" class="dim">loading…</p>
    <template v-if="state">
      <p v-if="!connected" class="warn">live updates disconnected, reconnecting…</p>
      <p v-else class="live-ago"><span class="pulse" aria-hidden="true" /> live · updated {{ fresh }}</p>
      <HeaderStrip :o="state" />
      <div class="cols glance-primary">
        <NowCard :now="state.now" :state="state.state" />
        <template v-if="!narrow">
          <div class="stack">
            <PlanCard :o="state" />
            <ProofCard :name="name" :proof="state.proof" />
          </div>
          <TicketsCard :name="name" :tickets="state.tickets" />
        </template>
      </div>
      <details v-if="narrow" class="glance-more">
        <summary>Plan, proof &amp; tickets</summary>
        <div class="glance-stack">
          <PlanCard :o="state" />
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
      <p v-if="narrow" class="dim glance-hint">Loop start/stop lives under <router-link :to="`/p/${encodeURIComponent(name)}/settings`">Settings</router-link>.</p>
    </template>
  </main>
</template>
