<script setup lang="ts">
import { computed } from 'vue'
import { inline } from '../markdown'

const props = defineProps<{ text: string }>()
const nodes = computed(() => inline(props.text))
const Render = () => nodes.value
</script>

<template><Render /></template>
