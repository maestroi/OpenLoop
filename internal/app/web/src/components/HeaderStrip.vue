<script setup lang="ts">
import { detour, isMVP, milestoneName, milestoneShare, roleLabel } from '../format'
import { computed } from 'vue'
import type { Overview } from '../types'

const props = defineProps<{ o: Overview }>()
const total = computed(() => props.o.done + props.o.open + props.o.blocked)
const pct = (n: number) => (total.value ? (100 * n) / total.value : 0)
const ms = computed(() => milestoneShare(props.o.milestones))
</script>

<template>
  <section class="strip">
    <div class="strip-head">
      <h1>{{ o.name }}</h1>
      <span class="pill" :class="o.state">{{ o.state }}</span>
      <span class="ladder">{{ o.ladder }}</span>
      <span v-if="o.endpointUp !== undefined" class="pill endpoint" :class="o.endpointUp ? 'running' : 'bad'" :title="o.endpointUp ? 'model endpoint up (probed every 30s)' : 'model endpoint down (probed every 30s)'">● {{ o.endpointUp ? 'online' : 'offline' }}</span>
      <slot />
    </div>
    <p v-if="o.light" class="light-line">{{ o.light.line }}</p>
    <div v-else class="progress">
      <div class="bar">
        <i v-if="ms" class="done" :style="{ width: (100 * ms.done) / ms.total + '%' }"></i><template v-else><i class="done" :style="{ width: pct(o.done) + '%' }"></i><i class="blocked" :style="{ width: pct(o.blocked) + '%' }"></i></template>
      </div>
      <span class="counts"><template v-if="ms">{{ ms.done }}/{{ ms.total }} milestones · </template>{{ o.done }} done · {{ o.open }} open · {{ o.blocked }} blocked</span>
    </div>
    <div v-if="o.milestones && o.milestones.length" class="chips">
      <router-link v-for="m in o.milestones" :key="m.id" class="chip" :class="m.state" :to="`/p/${encodeURIComponent(o.name)}/proof${m.id === 'DONE' ? '' : '?m=' + m.id}`" :title="(m.at ? `${m.title} (closed ${m.at} into the run)` : m.title) + ' — click for its proof'">{{ m.id }}<span v-if="m.id !== 'DONE'" class="name">{{ milestoneName(m.title) }}</span><b v-if="isMVP(m.title)" class="mvp" title="from here a person can really use it">playable</b><small v-if="m.at" class="at">{{ m.at }}</small><small v-if="m.state === 'active' && detour(o.now?.increment)" class="detour" :title="o.now?.increment">{{ detour(o.now?.increment) }}</small></router-link>
    </div>
    <p class="nowline" :title="o.now?.increment"><template v-if="o.now"><span class="live">●</span> now: <b>{{ roleLabel(o.now.role) }}</b><template v-if="o.now.increment"> on {{ o.now.increment }}</template><span class="dim"> · {{ o.now.steps }} steps<template v-if="o.now.calls?.length"> · latest: {{ o.now.calls[o.now.calls.length - 1] }}</template></span></template><span v-else class="dim">{{ o.state === 'running' ? 'between sessions' : o.state }}</span></p>
    <div class="stats">
      <div><b>{{ o.uptime || '–' }}</b><small>uptime</small></div>
      <div><b>{{ o.age || '–' }}</b><small>since first start</small></div>
      <template v-if="!o.light">
        <div><b>{{ o.stats.greens }}</b><small>greens this run</small></div>
        <div><b>{{ o.stats.capAborts }}</b><small>cap aborts</small></div>
        <div><b>{{ o.stats.medianCtx || '–' }}</b><small>median ctx (green)</small></div>
      </template>
      <div><router-link class="more" :to="`/p/${encodeURIComponent(o.name)}/logs`">session stats per role ▸</router-link></div>
    </div>
  </section>
</template>
