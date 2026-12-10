<script setup lang="ts">
import { ref } from 'vue'
import { post, projectPath } from '../api'
import { useWhoami } from '../whoami'

const props = defineProps<{ name: string; restartOnly?: boolean; state?: string }>()
const { isAdmin } = useWhoami()
const msg = ref('')

async function run(action: 'start' | 'stop' | 'restart') {
  if (!confirm(`${action} ${props.name}?${action === 'restart' ? ' The running attempt is discarded.' : ''}`)) return
  try { msg.value = (await post<{ message?: string }>(projectPath(props.name, `/${action}`))).message ?? 'done' } catch (e: any) { msg.value = String(e.message ?? e) }
}
</script>

<template>
  <span v-if="isAdmin()" class="controls">
    <button v-if="!restartOnly && state !== 'running' && state !== 'waiting'" class="btn" @click="run('start')">start</button>
    <button v-if="!restartOnly && (state === undefined || state === 'running' || state === 'waiting')" class="btn stop" @click="run('stop')">stop</button>
    <button class="btn" @click="run('restart')">restart</button>
    <span v-if="msg" class="dim">{{ msg }}</span>
  </span>
</template>
