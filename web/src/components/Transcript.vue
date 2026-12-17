<script setup lang="ts">
import { ref, watch } from 'vue'
import { getJSON, projectPath } from '../api'

interface Part { kind: string; tool?: string; input?: string; output?: string; text?: string }
const props = defineProps<{ name: string; id: string }>()
const parts = ref<Part[]>([])
const title = ref('')
const error = ref('')

watch(() => props.id, async (id) => {
  parts.value = []; error.value = ''
  if (!id) return
  try {
    const t = await getJSON<{ title: string; parts: Part[] }>(projectPath(props.name, `/sessions/${encodeURIComponent(id)}`))
    title.value = t.title; parts.value = t.parts
  } catch (e: any) { error.value = String(e.message ?? e) }
}, { immediate: true })
</script>

<template>
  <div class="transcript">
    <h3>{{ title || id }}</h3>
    <p v-if="error" class="err">{{ error }}</p>
    <div v-for="(p, i) in parts" :key="i" class="part" :class="p.kind">
      <details v-if="p.kind === 'tool'" class="part" :class="p.kind">
        <summary><b>{{ p.tool }}</b></summary>
        <pre class="in">{{ p.input }}</pre>
        <pre class="out">{{ p.output }}</pre>
      </details>
      <pre v-else class="txt">{{ p.text }}</pre>
    </div>
  </div>
</template>
