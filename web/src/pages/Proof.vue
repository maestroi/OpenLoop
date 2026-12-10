<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON, projectPath } from '../api'
import { useProject } from '../store'
import type { ProofRow } from '../types'
import TopBar from '../components/TopBar.vue'
import ProofList from '../components/ProofList.vue'

const route = useRoute()
const name = computed(() => String(route.params.name))
const rows = ref<ProofRow[]>([])
const error = ref('')
const load = async () => {
  try { rows.value = await getJSON<ProofRow[]>(projectPath(name.value, '/proof')); error.value = '' } catch (e: any) { error.value = String(e.message ?? e) }
}
const { state } = useProject(name.value) // its proof events tell us when to re-read the list
load()
watch(() => JSON.stringify(state.value?.proof), load)
</script>

<template>
  <TopBar :name="name" />
  <main>
    <p v-if="error" class="err">{{ error }}</p>
    <ProofList :name="name" :rows="rows" />
  </main>
</template>
