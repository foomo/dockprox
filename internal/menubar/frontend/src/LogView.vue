<script setup lang="ts">
// LogView shows log lines as text only.
defineProps<{ lines: string[] }>();
</script>

<template>
  <div class="log">
    <div v-for="(line, i) in lines" :key="i" class="line">{{ line }}</div>
  </div>
</template>
