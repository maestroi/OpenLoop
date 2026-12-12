<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { copyText } from '../clipboard'
import { projectPath } from '../api'
import LogLine from './LogLine.vue'

const props = defineProps<{ name: string; lines: string[]; follow?: boolean }>()
const box = ref<HTMLElement | null>(null)
// newest line on top, so following the log needs no scrolling
const newestFirst = computed(() => [...props.lines].reverse())
const copied = ref('')

// Lines are rendered as text nodes only; log content never becomes HTML.
watch(() => [props.lines.length, props.follow], async () => {
  await nextTick()
  if (props.follow && box.value) box.value.scrollTop = 0
})

async function copy(text: string, what: string) {
  await copyText(text)
  copied.value = what
  setTimeout(() => (copied.value = ''), 1500)
}
const copySelection = () => copy(String(window.getSelection() ?? ''), 'selection')
const copyLast = () => copy(props.lines.slice(-200).join('\n'), 'last 200 lines')
</script>

<template>
  <div class="logview">
    <div class="toolbar">
      <button class="btn" @click="copySelection"><span class="lbl-full">copy selection</span><span class="lbl-short">copy</span></button>
      <button class="btn copy200" @click="copyLast"><span class="lbl-full">copy last 200 lines</span><span class="lbl-short">last 200</span></button>
      <a class="btn" :href="projectPath(name, '/log?lines=5000')" download="openloop.log">download</a>
      <span v-if="copied" class="dim">copied {{ copied }}</span>
      <slot />
    </div>
    <div ref="box" class="log tall"><LogLine v-for="(l, i) in newestFirst" :key="i" :text="l" /></div>
  </div>
</template>
