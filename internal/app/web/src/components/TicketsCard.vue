<script setup lang="ts">
import type { Ticket } from '../types'
import TicketList from './TicketList.vue'

defineProps<{ name: string; tickets: Ticket[] }>()
</script>

<template>
  <TicketList :name="name" :tickets="tickets" mode="compact" />
</template>
