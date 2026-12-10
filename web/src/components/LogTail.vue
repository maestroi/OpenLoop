<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { lineClass } from '../format'

const props = defineProps<{ lines: string[] }>()
const follow = ref(true)
const box = ref<HTMLElement | null>(null)
// Log text is always rendered as text, never as HTML.
watch(() => props.lines, async () => {
  await nextTick()
  if (follow.value && box.value) box.value.scrollTop = box.value.scrollHeight
}, { deep: true })
</script>

<template>
  <section class="card logtail">
    <h2>Log <label class="follow"><input type="checkbox" v-model="follow" /> follow</label></h2>
    <div ref="box" class="log"><div v-for="(l, i) in lines" :key="i" class="ln" :class="lineClass(l)">{{ l }}</div></div>
  </section>
</template>
