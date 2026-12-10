<template>
  <!-- keyed by project: switching project remounts the page, so its data and live connection are the new project's -->
  <router-view :key="String($route.params.name ?? '')" />
</template>
