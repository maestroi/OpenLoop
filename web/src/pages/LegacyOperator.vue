<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import OperatorCard from '../components/OperatorCard.vue'

const route = useRoute()
const name = computed(() => String(route.params.name))
</script>

<template>
  <main class="operator-page">
    <OperatorCard :name="name" page />
  </main>
</template>
