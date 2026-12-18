<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON, getText, projectPath } from '../api'
import { copyText } from '../clipboard'
import Markdown from '../components/Markdown.vue'

// the server's allow-list (serve.go viewable); the client never names a path
const FILES: [string, string][] = [['goal', 'GOAL.md'], ['accept', 'ACCEPTANCE.md'], ['arch', 'ARCHITECTURE.md'], ['plan', 'PLAN.md'], ['plan-archive', 'PLAN-archive.md'], ['notes', 'NOTES.md'], ['lessons', 'LESSONS.md'],
  ['direction', 'DIRECTION.md'], ['hints', 'HINTS.md'], ['tools', 'TOOLS.md'], ['checks', 'CHECKS.md'], ['refs', 'REFERENCES.md'], ['tickets', 'TICKETS.md'], ['wiki:INDEX', 'Wiki'], ['log', 'openloop.log']]
const route = useRoute()
const name = computed(() => String(route.params.name))
const key = ref('plan')
const text = ref('')
const error = ref('')
const raw = ref(false)
const isMD = computed(() => key.value !== 'log')
// the wiki: wiki/*.md in the repo; the server lists the articles, a [[Title]] link opens one
const articles = ref<string[]>([])
const inWiki = computed(() => key.value.startsWith('wiki:'))
watch(inWiki, async (w) => { if (w) articles.value = await getJSON<string[]>(projectPath(name.value, '/wiki')).catch(() => []) }, { immediate: true })
const follow = (e: MouseEvent) => {
  const a = (e.target as HTMLElement).closest('a.wikilink') as HTMLElement | null
  if (a) { e.preventDefault(); key.value = 'wiki:' + a.dataset.wiki }
}

watch(key, async (k) => {
  error.value = ''
  try { text.value = await getText(projectPath(name.value, `/files/${encodeURIComponent(k)}`)) } catch { text.value = ''; error.value = k.startsWith('wiki:') ? 'no such wiki article yet' : 'not present in this project' }
}, { immediate: true })

const download = () => {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([text.value], { type: 'text/plain' }))
  a.download = key.value.startsWith('wiki:') ? key.value.slice(5) + '.md' : FILES.find((f) => f[0] === key.value)![1]
  a.click()
  URL.revokeObjectURL(a.href)
}
</script>

<template>
  <main class="files">
    <nav class="flist"><template v-for="[k, n] in FILES" :key="k"><a href="#" :class="{ on: k === key || (k === 'wiki:INDEX' && inWiki) }" @click.prevent="key = k">{{ n }}</a><template v-if="k === 'wiki:INDEX' && inWiki"><a v-for="a in articles.filter((x) => x !== 'INDEX')" :key="a" href="#" class="sub" :class="{ on: key === 'wiki:' + a }" @click.prevent="key = 'wiki:' + a">{{ a }}</a></template></template></nav>
    <section class="card" @click="follow">
      <div class="toolbar"><button class="btn" @click="copyText(text)">copy</button><button class="btn" @click="download">download</button><label v-if="isMD" class="dim"><input type="checkbox" v-model="raw" /> raw</label></div>
      <p v-if="error" class="dim">{{ error }}</p>
      <Markdown v-if="isMD && !raw" :src="text" class="mdfile" />
      <pre v-else class="raw">{{ text }}</pre>
    </section>
  </main>
</template>
