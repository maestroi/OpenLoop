<script setup lang="ts">
import { ref } from 'vue'
import { post } from '../api'
import RungSelect from './RungSelect.vue'

const props = defineProps<{ models: string[] }>()
const emit = defineEmits<{ created: []; message: [text: string, bad: boolean] }>()
const name = ref('')
const brief = ref('')
const evidence = ref(true)
const tdd = ref(true)
const remote = ref('')
const rungs = ref(['', '', ''])
let seeded = false

// default first rung: a qwen4 model if the catalog has one, else the first model (as before)
function seed() {
  if (!seeded && props.models.length) { seeded = true; rungs.value = [props.models.find((m) => /qwen4/.test(m)) ?? props.models[0], '', ''] }
}
seed()

async function create() {
  seed()
  try {
    const r = await post<{ message?: string }>('/api/projects', { name: name.value, brief: brief.value, evidence: evidence.value, tdd: tdd.value, remote: remote.value, ladder: rungs.value.filter((x) => x.trim()).join(',') })
    emit('message', r.message ?? 'created', false)
    emit('created')
  } catch (e: any) { emit('message', String(e.message ?? e), true) }
}
</script>

<template>
  <section class="card">
    <h2>New project</h2>
    <form class="newproject" @submit.prevent="create">
      <label>Name (letters, digits, dashes)<input v-model="name" placeholder="qwenboy" required pattern="[a-z0-9][a-z0-9\-]{0,39}" /></label>
      <label>Brief: what to build, language/stack, and what "working" looks like. It becomes GOAL.md.<textarea v-model="brief" rows="6" required></textarea></label>
      <label class="check"><input v-model="evidence" type="checkbox" /> Add the evidence rule (the agent must build a proof-of-work check first and may not claim what it did not run). Recommended.</label>
      <label class="check"><input v-model="tdd" type="checkbox" /> Enforce test-first (every code change needs a new test in its own file that fails on the old code). Recommended.</label>
      <label>GitHub repository over SSH, e.g. git@github.com:you/qwenboy.git (create it empty first; leave blank for a local-only project)<input v-model="remote" placeholder="git@github.com:owner/repo.git" /></label>
      <div>Models <RungSelect v-model="rungs" :models="models" /></div>
      <button class="btn">create</button>
    </form>
  </section>
</template>
