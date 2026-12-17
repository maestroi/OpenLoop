<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import { useWhoami } from '../whoami'
import Chat from '../components/Chat.vue'
const route = useRoute()
const name = computed(() => String(route.params.name ?? ''))
const { isAdmin, role } = useWhoami()
</script>

<template>
  <Chat v-if="isAdmin()" :key="name" :name="name" />
  <template v-else-if="role">
    <main>Chat requires an administrator account.</main>
  </template>
</template>
