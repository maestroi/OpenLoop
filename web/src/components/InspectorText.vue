<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'

defineProps<{ text: string }>()
const content = ref<HTMLElement>()
const expanded = ref(false)
const clipped = ref(false)
let observer: ResizeObserver | undefined

onMounted(() => {
  const el = content.value!
  observer = new ResizeObserver(() => {
    if (!expanded.value) clipped.value = el.scrollHeight > el.clientHeight
  })
  observer.observe(el)
})
onUnmounted(() => observer?.disconnect())
</script>

<template>
  <div>
    <div ref="content" class="copy" :class="{ preview: !expanded }">{{ text }}</div>
    <button v-if="clipped" type="button" class="toggle" :aria-expanded="expanded" @click="expanded = !expanded">
      {{ expanded ? 'Show less' : 'Show more' }}
    </button>
  </div>
</template>

<style scoped>
.copy { white-space: pre-wrap }
.preview { display:-webkit-box; -webkit-box-orient:vertical; -webkit-line-clamp:4; overflow:hidden }
.toggle { background:none; border:0; color:var(--accent); padding:5px 0; cursor:pointer; font:inherit; font-size:13px }
.toggle:hover { text-decoration:underline }
</style>
