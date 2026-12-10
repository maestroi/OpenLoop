<script setup lang="ts">
import { useRoute } from 'vue-router'
import { computed } from 'vue'
import { useProject } from '../store'
import TopBar from '../components/TopBar.vue'
import SessionStats from '../components/SessionStats.vue'
import HeaderStrip from '../components/HeaderStrip.vue'
import NowCard from '../components/NowCard.vue'
import PlanCard from '../components/PlanCard.vue'
import ProofCard from '../components/ProofCard.vue'
import TicketsCard from '../components/TicketsCard.vue'
import Timeline from '../components/Timeline.vue'
import LogTail from '../components/LogTail.vue'
import ProjectControls from '../components/ProjectControls.vue'

const route = useRoute()
const name = computed(() => String(route.params.name))
const { state, connected, error } = useProject(name.value)
</script>

<template>
  <TopBar :name="name" />
  <main class="overview">
    <p v-if="error" class="err">{{ error }}</p>
    <p v-if="!state && !error" class="dim">loading…</p>
    <template v-if="state">
      <p v-if="!connected" class="warn">live updates disconnected, reconnecting…</p>
      <div class="top">
        <HeaderStrip :o="state"><ProjectControls :name="name" :state="state.state" /></HeaderStrip>
        <SessionStats :name="name" compact />
      </div>
      <div class="cols">
        <NowCard :now="state.now" :state="state.state" />
        <div class="stack">
          <PlanCard :o="state" />
          <ProofCard :name="name" :proof="state.proof" />
        </div>
        <TicketsCard :name="name" :tickets="state.tickets" />
      </div>
      <div class="halves">
        <Timeline :name="name" :events="state.timeline" />
        <LogTail :lines="state.logTail" />
      </div>
    </template>
  </main>
</template>
