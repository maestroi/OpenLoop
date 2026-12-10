<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { lineClass } from '../format'

const props = defineProps<{ lines: string[] }>()
const follow = ref(true)
const box = ref<HTMLElement | null>(null)
// newest line on top, so following the log needs no scrolling
const newestFirst = computed(() => [...props.lines].reverse())
// Log text is always rendered as text, never as HTML.
watch(() => props.lines, async () => {
  await nextTick()
  if (follow.value && box.value) box.value.scrollTop = 0
}, { deep: true })
</script>

<template>
  <section class="card logtail">
    <h2>Log <label class="follow"><input type="checkbox" v-model="follow" /> follow</label></h2>
    <div ref="box" class="log"><div v-for="(l, i) in newestFirst" :key="i" class="ln" :class="lineClass(l)">{{ l }}</div></div>
  </section>
</template>
