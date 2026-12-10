<script setup lang="ts">
import { computed } from 'vue'
import { markdown } from '../markdown'

const props = defineProps<{ src: string }>()
const nodes = computed(() => markdown(props.src))
const Render = () => nodes.value
</script>

<template><div class="md"><Render /></div></template>
