<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import type { NowView } from '../types'
import { elapsed, kTok, roleHelp, roleLabel } from '../format'

defineProps<{ now: NowView | null; state?: string }>()
const tick = ref(Date.now())
const timer = setInterval(() => (tick.value = Date.now()), 1000)
onBeforeUnmount(() => clearInterval(timer))
</script>

<template>
  <section class="card now">
    <h2>Now <span v-if="now" class="right"><span class="live">●</span> <span :title="roleHelp(now.role)">{{ roleLabel(now.role) }}</span> · {{ elapsed(now.started, tick) }}</span></h2>
    <p v-if="!now" class="idle">{{ state === 'running' ? 'between sessions' : (state || 'stopped') }}</p>
    <template v-else>
      <p class="inc clamp2" :title="now.increment">{{ now.increment }}</p>
      <template v-if="now.model">
      <p class="dim">{{ now.model }} · {{ now.steps }} steps · {{ now.tools }} tools</p>
      <div v-if="now.ctxCap > 0" class="ctx">
        <div class="bar"><i :style="{ width: Math.min(100, (100 * now.ctx) / now.ctxCap) + '%' }" :class="{ hot: now.ctx > now.ctxCap * 0.8 }"></i></div>
        <small>context {{ kTok(now.ctx) }} / {{ kTok(now.ctxCap) }}</small>
      </div>
      <p v-else class="dim">context {{ kTok(now.ctx) }}</p>
      </template>
      <p v-if="now.buildsOn" class="builds">builds on the previous attempt's handoff</p>
      <ul class="calls"><li v-for="(c, i) in [...now.calls].reverse()" :key="i" :class="{ latest: i === 0 }"><b>{{ c.split(' ')[0] }}</b> {{ c.slice(c.indexOf(' ') + 1) }}</li></ul>
    </template>
  </section>
</template>
