<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getText, projectPath } from '../api'
import { copyText } from '../clipboard'
import TopBar from '../components/TopBar.vue'
import Markdown from '../components/Markdown.vue'

// the server's allow-list (serve.go viewable); the client never names a path
const FILES: [string, string][] = [['goal', 'GOAL.md'], ['accept', 'ACCEPTANCE.md'], ['arch', 'ARCHITECTURE.md'], ['plan', 'PLAN.md'], ['plan-archive', 'PLAN-archive.md'], ['notes', 'NOTES.md'], ['lessons', 'LESSONS.md'],
  ['direction', 'DIRECTION.md'], ['hints', 'HINTS.md'], ['tools', 'TOOLS.md'], ['checks', 'CHECKS.md'], ['refs', 'REFERENCES.md'], ['tickets', 'TICKETS.md'], ['log', 'openloop.log']]
const route = useRoute()
const name = computed(() => String(route.params.name))
const key = ref('plan')
const text = ref('')
const error = ref('')
const raw = ref(false)
const isMD = computed(() => key.value !== 'log')

watch(key, async (k) => {
  error.value = ''
  try { text.value = await getText(projectPath(name.value, `/files/${k}`)) } catch { text.value = ''; error.value = 'not present in this project' }
}, { immediate: true })

const download = () => {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([text.value], { type: 'text/plain' }))
  a.download = FILES.find((f) => f[0] === key.value)![1]
  a.click()
  URL.revokeObjectURL(a.href)
}
</script>

<template>
  <TopBar :name="name" />
  <main class="files">
    <nav class="flist"><a v-for="[k, n] in FILES" :key="k" href="#" :class="{ on: k === key }" @click.prevent="key = k">{{ n }}</a></nav>
    <section class="card">
      <div class="toolbar"><button class="btn" @click="copyText(text)">copy</button><button class="btn" @click="download">download</button><label v-if="isMD" class="dim"><input type="checkbox" v-model="raw" /> raw</label></div>
      <p v-if="error" class="dim">{{ error }}</p>
      <Markdown v-if="isMD && !raw" :src="text" class="mdfile" />
      <pre v-else class="raw">{{ text }}</pre>
    </section>
  </main>
</template>
