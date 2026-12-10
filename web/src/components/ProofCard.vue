<script setup lang="ts">
import type { ProofRow } from '../types'
defineProps<{ name: string; proof: ProofRow | null }>()
const img = (name: string, f: string) => `/evidence?p=${encodeURIComponent(name)}&f=${encodeURIComponent(f)}`
</script>

<template>
  <section class="card proof">
    <h2>Proof <router-link class="right more" :to="`/p/${encodeURIComponent(name)}/proof`">all checks ▸</router-link></h2>
    <p v-if="!proof" class="dim">no check has run yet</p>
    <template v-else>
      <p><b>{{ proof.check }}</b> <span v-if="proof.milestone" class="tag">{{ proof.milestone }}</span>
        <span class="pill" :class="proof.ran ? (proof.pass ? 'ok' : 'bad') : 'idle'">{{ proof.ran ? (proof.pass ? 'pass' : 'fail') : proof.lastPass ? 'passed' : 'pending' }}</span>
        <span v-if="proof.metric !== undefined" class="metric">metric {{ proof.metric }}</span></p>
      <div class="frames">
        <figure v-if="proof.ours"><img :src="img(name, proof.ours)" alt="ours" /><figcaption>ours</figcaption></figure>
        <figure v-if="proof.ref"><img :src="img(name, proof.ref)" alt="reference" /><figcaption>reference</figcaption></figure>
      </div>
    </template>
  </section>
</template>
