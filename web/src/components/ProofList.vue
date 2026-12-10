<script setup lang="ts">
import { computed, ref } from 'vue'
import type { ProofRow as Row } from '../types'
import ProofRow from './ProofRow.vue'

const props = defineProps<{ name: string; rows: Row[] }>()
const showAll = ref(false)
const labelled = computed(() => props.rows.filter((r) => !r.unlabelled))
const unlabelled = computed(() => props.rows.filter((r) => r.unlabelled))
</script>

<template>
  <div class="prooflist">
    <ProofRow v-for="r in labelled" :key="r.check" :name="name" :row="r" />
    <p v-if="!labelled.length" class="dim">no checks recorded yet</p>
    <template v-if="unlabelled.length">
      <button class="fold btn" @click="showAll = !showAll">{{ showAll ? 'hide' : `show (${unlabelled.length})` }} unlabelled frames</button>
      <template v-if="showAll"><ProofRow v-for="r in unlabelled" :key="r.check" :name="name" :row="r" /></template>
    </template>
  </div>
</template>
