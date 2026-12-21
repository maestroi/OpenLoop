<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { getJSON } from './api'
import { useWhoami } from './whoami'
import './workspace.css'

const { isAdmin } = useWhoami()
const route = useRoute()
const name = computed(() => String(route.params.name || ''))
const links = [
  ['operator','Chat','M4 4h16v12H9l-5 4Z'],
  ['overview','Overview','M3 3h7v7H3z M14 3h7v7h-7z M3 14h7v7H3z M14 14h7v7h-7z'],
  ['proof','Proof','M12 2l8 3v6q0 7-8 11-8-4-8-11V5z M8 11l3 3 5-5'],
  ['plan','Plan','M9 6h12M9 12h12M9 18h12M3 6h1M3 12h1M3 18h1'],
  ['wiki','Wiki','M4 4h6q2 0 2 2v14q0-2-2-2H4z M20 4h-6q-2 0-2 2v14q0-2 2-2h6z'],
  ['logs','Logs','M3 5l7 7-7 7M12 19h9'],
  ['files','Files','M3 5h7l2 3h9v12H3z'],
  ['settings','Settings','M4 7h4m4 0h8M4 17h8m4 0h4M8 5h4v4H8zM12 15h4v4h-4z'],
]
const page = computed(() => route.path.split('/').filter(Boolean).pop())
const titles: Record<string, string> = {projects:'All projects',new:'New project',legacy:'Claude inbox tools',ideas:'Ideas'}
const title = computed(() => links.find(([id]) => id === page.value)?.[1] ||
  titles[page.value || ''] || 'OpenLoop')
const drawer = ref(false)
const rows = ref<{name:string; state:string}[]>([])
const projects = computed(() => name.value && !rows.value.some(p=>p.name===name.value)
  ? [{name:name.value,state:''},...rows.value] : rows.value)
const expanded = ref<Record<string,boolean>>({})
const content = ref<HTMLElement>()
async function refresh() {
  try { rows.value = await getJSON('/api/projects') } catch { /* direct project links still work */ }
}
// Keep the project list current even when a worker finishes on another tab.
let timer: ReturnType<typeof setInterval>
onMounted(() => {
  refresh()
  timer = setInterval(refresh, 30000)
})
onBeforeUnmount(() => clearInterval(timer))
watch(name, n => { if (n) expanded.value[n] = true }, {immediate:true})
watch(() => route.path, () => {
  drawer.value = false
  if (content.value) content.value.scrollTop = 0
  if (!name.value) refresh()
})
const demo = document.documentElement.hasAttribute('data-demo')
</script>

<template>
  <div class="shell" @keydown.esc="drawer=false">
    <button v-if="drawer" class="shade" aria-label="Close navigation" @click="drawer=false"/>
    <aside class="rail" :class="{reveal:drawer}" @click="($event.target as Element).closest('a') && (drawer=false)">
      <router-link class="logo" to="/projects"><span>◎</span> OpenLoop</router-link>
      <router-link v-if="isAdmin()" class="workspace-link" to="/operator">◎　Workspace chat</router-link>
      <router-link v-if="isAdmin()" class="create" to="/projects/new">＋　New project</router-link>
      <router-link to="/projects">All projects</router-link>
      <router-link v-if="isAdmin()" to="/ideas">Ideas</router-link>
      <h2>Projects</h2>
      <div v-for="project in projects" :key="project.name" class="tree">
        <button class="branch" :aria-expanded="!!expanded[project.name]" @click="expanded[project.name]=!expanded[project.name]">
          <span>{{ expanded[project.name] ? '⌄' : '›' }}</span>
          <strong>{{ project.name }}</strong>
          <i :class="project.state" :title="project.state"/>
        </button>
        <nav v-show="expanded[project.name]">
          <template v-for="[id,label,icon] in links" :key="id">
            <router-link v-if="id!=='operator' || isAdmin()" :to="'/p/'+encodeURIComponent(project.name)+'/'+id">
              <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true"><path :d="icon"/></svg>
              {{ label }}
            </router-link>
          </template>
        </nav>
      </div>
      <div id="chat-links" v-show="page==='operator' && (!name || expanded[name])" @click="drawer=false"/>
      <a v-if="!demo" class="exit" href="/logout">Sign out</a>
    </aside>
    <div class="canvas">
      <header class="crumb">
        <button aria-label="Toggle navigation" @click="drawer=!drawer">☰</button>
        <span v-if="name">{{ name }}　/</span>
        <strong>{{ !name && page==='operator' ? 'Workspace chat' : title }}</strong>
        <small v-if="demo">Demo · simulated data</small>
        <router-link v-if="name && page!=='operator' && isAdmin()" :to="'/p/'+encodeURIComponent(name)+'/operator'">Open chat</router-link>
        <div id="chat-actions" v-show="page==='operator'"/>
      </header>
      <div ref="content" class="content" :class="{conversation:page==='operator'}">
        <router-view v-slot="{Component}">
          <KeepAlive :key="name" include="Operator">
            <component :is="Component" :key="route.path"/>
          </KeepAlive>
        </router-view>
      </div>
    </div>
  </div>
</template>
