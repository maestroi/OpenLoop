<script setup lang="ts">
// Three model rungs: attempt 1 uses the first, attempt 2 the second, and so on. A text box when the catalog is empty.
const props = defineProps<{ modelValue: string[]; models: string[] }>()
const emit = defineEmits<{ 'update:modelValue': [string[]] }>()
const labels = ['1st try', 'then', 'then']
const set = (i: number, v: string) => emit('update:modelValue', props.modelValue.map((x, j) => (j === i ? v : x)))
</script>

<template>
  <span class="rungs">
    <template v-for="i in 3" :key="i">
      <select v-if="models.length" :value="modelValue[i - 1]" :title="labels[i - 1]" @change="set(i - 1, ($event.target as HTMLSelectElement).value)">
        <option v-if="i > 1" value="">(none)</option>
        <option v-for="m in models" :key="m" :value="m">{{ m }}</option>
      </select>
      <input v-else :value="modelValue[i - 1]" :title="labels[i - 1]" placeholder="provider/model#variant" @input="set(i - 1, ($event.target as HTMLInputElement).value)" />
    </template>
  </span>
</template>
