<script setup lang="ts">
import { useRoute } from 'vue-router'
import { useWhoami } from '../whoami'
import OperatorChat from '../components/OperatorChat.vue'
import TopBar from '../components/TopBar.vue'
const name = String(useRoute().params.name)
const { isAdmin, role } = useWhoami()
</script>

<template>
  <OperatorChat v-if="isAdmin()" :name="name" />
  <template v-else-if="role">
    <TopBar :name="name" />
    <main>Operator chat requires an administrator account.</main>
  </template>
</template>
