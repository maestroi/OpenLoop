<script setup lang="ts">
import { ref, watch } from 'vue'
import { post } from '../api'
import RungSelect from './RungSelect.vue'

const props = defineProps<{ models: string[]; initialBrief?: string }>()
const emit = defineEmits<{ created: []; message: [text: string, bad: boolean] }>()
const name = ref('')
const brief = ref(props.initialBrief ?? '')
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
watch(() => props.models, seed)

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
  <form class="newproject" @submit.prevent="create">
    <p class="dim">Create a stopped project. Review its files, then choose Start on its project card when ready.</p>
    <label>1. Project name (lowercase letters, digits and dashes)<input v-model="name" placeholder="qwenboy" required pattern="[a-z0-9][a-z0-9\-]{0,39}" /></label>
    <label>2. Describe the goal and how to verify it. This becomes GOAL.md.<textarea v-model="brief" rows="5" minlength="20" maxlength="16000" placeholder="Build a Go CLI that exports tasks as CSV. Verify that commas and quotes survive a round trip." required></textarea></label>
    <label class="check"><input v-model="evidence" type="checkbox" /> Add the evidence rule (proof-of-work check first; no claims without a run). Recommended.</label>
    <label class="check"><input v-model="tdd" type="checkbox" /> Enforce test-first (each change needs a failing test first). Recommended.</label>
    <label>3. Optional GitHub SSH remote. Leave blank for local only.<input v-model="remote" placeholder="git@github.com:owner/repo.git" /></label>
    <div class="models-row"><span class="dim">4. Worker models in retry order</span> <RungSelect v-model="rungs" :models="models" /></div>
    <p v-if="remote" class="dim">Use an empty repository. Add the deploy key shown after creation, then choose Connect.</p>
    <button class="btn">Create project</button>
  </form>
</template>
