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
const all = ref<ProofRow[]>([])
const only = computed(() => String(route.query.m ?? '')) // ?m=M2: just that milestone's checks (from a header chip)
const current = computed(() => all.value.filter((r) => !r.earlier))
const earlier = computed(() => all.value.filter((r) => r.earlier)) // checks and evidence of the goals before this one
const rows = computed(() => (only.value ? current.value.filter((r) => r.milestone === only.value) : current.value))
const error = ref('')
const load = async () => {
  try { all.value = await getJSON<ProofRow[]>(projectPath(name.value, '/proof')); error.value = '' } catch (e: any) { error.value = String(e.message ?? e) }
}
const { state } = useProject(name.value) // its proof events tell us when to re-read the list
load()
watch(() => JSON.stringify(state.value?.proof), load)
</script>

<template>
  <TopBar :name="name" />
  <main>
    <p v-if="error" class="err">{{ error }}</p>
    <p v-if="only" class="dim">checks for {{ only }} · <router-link :to="`/p/${encodeURIComponent(name)}/proof`">all checks</router-link></p>
    <ProofList :name="name" :rows="rows" />
    <details v-if="!only && earlier.length" class="earlier">
      <summary>Earlier goals · {{ earlier.length }} checks and evidence</summary>
      <ProofList :name="name" :rows="earlier" />
    </details>
  </main>
</template>
