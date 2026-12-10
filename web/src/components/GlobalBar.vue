<script setup lang="ts">
import { useWhoami } from '../whoami'
const { isAdmin } = useWhoami()
</script>

<template>
  <header class="topbar global">
    <router-link to="/projects" class="brand">◯ OpenLoop</router-link>
    <nav>
      <router-link to="/projects" exact-active-class="on">Projects</router-link>
      <router-link v-if="isAdmin()" :to="{ path: '/projects', hash: '#new' }">New project</router-link>
    </nav>
    <a href="/logout" class="signout">Sign out</a>
  </header>
</template>
