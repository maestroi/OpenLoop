<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { getText, projectPath } from '../api'
import { parseGoalGlance } from '../goal'
import Markdown from './Markdown.vue'

const props = defineProps<{ name: string }>()

const text = ref('')
const error = ref('')
const loading = ref(false)
const open = ref(false)
const panel = ref<HTMLElement | null>(null)

const glance = computed(() => parseGoalGlance(text.value))

async function load() {
  loading.value = true
  error.value = ''
  try {
    text.value = await getText(projectPath(props.name, '/files/goal'))
  } catch {
    text.value = ''
    error.value = 'GOAL.md not present in this project'
  } finally {
    loading.value = false
  }
}

watch(() => props.name, load, { immediate: true })

async function show() {
  open.value = true
  await nextTick()
  panel.value?.focus()
}

function close() {
  open.value = false
}

defineExpose({ reload: load })
</script>

<template>
  <section class="card goal-glance">
    <div class="goal-glance-head">
      <h2>Goal</h2>
      <button type="button" class="btn ghost" :disabled="loading || !!error || !text" @click="show">Read full goal</button>
      <router-link class="more" :to="`/p/${encodeURIComponent(name)}/files`">files ▸</router-link>
    </div>
    <p v-if="loading" class="dim">loading…</p>
    <p v-else-if="error" class="dim">{{ error }}</p>
    <template v-else>
      <p class="goal-title clamp2" :title="glance.title">{{ glance.title }}</p>
      <p v-if="glance.summary" class="dim clamp2" :title="glance.summary">{{ glance.summary }}</p>
    </template>
  </section>

  <dialog v-if="open" class="goal-dlg create-dlg" open @keydown.escape.prevent="close">
    <div class="create-scrim" @click="close" />
    <div ref="panel" class="goal-panel create-panel card" role="dialog" aria-modal="true" aria-labelledby="goal-title" tabindex="-1">
      <div class="create-head">
        <h2 id="goal-title">GOAL.md</h2>
        <button type="button" class="btn ghost" @click="close" aria-label="Close">Close</button>
      </div>
      <Markdown :src="text" class="mdfile" />
    </div>
  </dialog>
</template>
