<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { getText, projectPath } from '../api'
import Markdown from './Markdown.vue'

const props = defineProps<{ name: string; open: boolean }>()
const emit = defineEmits<{ close: [] }>()

const text = ref('')
const error = ref('')
const loading = ref(false)
const panel = ref<HTMLElement | null>(null)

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

watch(
  () => [props.open, props.name] as const,
  async ([isOpen]) => {
    if (!isOpen) return
    await load()
    await nextTick()
    panel.value?.focus()
  },
)

function close() {
  emit('close')
}
</script>

<template>
  <dialog v-if="open" class="goal-dlg create-dlg" open @keydown.escape.prevent="close">
    <div class="create-scrim" @click="close" />
    <div ref="panel" class="goal-panel create-panel card" role="dialog" aria-modal="true" aria-labelledby="goal-title" tabindex="-1">
      <div class="create-head">
        <h2 id="goal-title">Goal</h2>
        <button type="button" class="btn ghost" @click="close" aria-label="Close">Close</button>
      </div>
      <p v-if="loading" class="dim">loading…</p>
      <p v-else-if="error" class="dim">{{ error }}</p>
      <Markdown v-else :src="text" class="mdfile" />
    </div>
  </dialog>
</template>
