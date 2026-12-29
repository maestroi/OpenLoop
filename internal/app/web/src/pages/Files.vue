<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ApiError, getJSON, getText, projectPath } from '../api'
import { copyText } from '../clipboard'
import Markdown from '../components/Markdown.vue'

// the server's allow-list (serve.go viewable); the client never names a path
const FILES: [string, string][] = [['goal', 'GOAL.md'], ['accept', 'ACCEPTANCE.md'], ['arch', 'ARCHITECTURE.md'], ['plan', 'PLAN.md'], ['plan-archive', 'PLAN-archive.md'], ['notes', 'NOTES.md'], ['lessons', 'LESSONS.md'],
  ['direction', 'DIRECTION.md'], ['hints', 'HINTS.md'], ['tools', 'TOOLS.md'], ['checks', 'CHECKS.md'], ['tryit', 'TRY-IT.md'], ['refs', 'REFERENCES.md'], ['tickets', 'TICKETS.md'], ['later', 'LATER.md'], ['log', 'openloop.log']]
const route = useRoute()
const name = computed(() => String(route.params.name))
// /wiki shows the project wiki (its own tab: verified knowledge about the target), /files the loop's files
const wikiPage = route.path.endsWith('/wiki')
const key = ref(wikiPage ? 'wiki:INDEX' : 'plan')
const text = ref('')
const error = ref('')
const raw = ref(false)
const isMD = computed(() => key.value !== 'log')
// the wiki: wiki/*.md in the repo; the server lists the articles, a [[Title]] link opens one
const listError = ref('')
const articles = ref<string[]>([])
const inWiki = computed(() => key.value.startsWith('wiki:'))
watch(inWiki, async (w) => { if (w) articles.value = await getJSON<string[]>(projectPath(name.value, '/wiki')).catch((e) => { listError.value = `Could not load the article list: ${e.message || e}`; return [] }) }, { immediate: true })
const nav = computed<[string, string][]>(() => wikiPage
  ? [['wiki:INDEX', 'Index'], ...articles.value.filter((a) => a !== 'INDEX').map((a): [string, string] => ['wiki:' + a, a])]
  : FILES)
const follow = (e: MouseEvent) => {
  const a = (e.target as HTMLElement).closest('a.wikilink') as HTMLElement | null
  if (a) { e.preventDefault(); key.value = 'wiki:' + a.dataset.wiki }
}

watch(key, async (k) => {
  error.value = ''
  try { text.value = await getText(projectPath(name.value, `/files/${encodeURIComponent(k)}`)) } catch (e: any) { text.value = ''; error.value = !(e instanceof ApiError && e.status === 404) ? `Could not load it: ${e.message || e}` : k.startsWith('wiki:') ? (k === 'wiki:INDEX' ? 'no wiki yet: sessions start it as they learn how the target works' : 'no such wiki article yet') : 'not present in this project' }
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
    <nav class="flist"><a v-for="[k, n] in nav" :key="k" href="#" :class="{ on: k === key }" @click.prevent="key = k">{{ n }}</a></nav>
    <section class="card" @click="follow">
      <div class="toolbar"><button class="btn" @click="copyText(text)">copy</button><button class="btn" @click="download">download</button><label v-if="isMD" class="dim"><input type="checkbox" v-model="raw" /> raw</label></div>
      <p v-if="listError" class="msg bad" role="alert">{{ listError }}</p>
      <p v-if="error" class="dim">{{ error }}</p>
      <Markdown v-if="isMD && !raw" :src="text" class="mdfile" />
      <pre v-else class="raw">{{ text }}</pre>
    </section>
  </main>
</template>
