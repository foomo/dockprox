<script lang="ts">
export interface LogLine {
  id: number;
  text: string;
}
</script>

<script setup lang="ts">
// LogView shows log lines as text only.
defineProps<{ lines: LogLine[] }>();
</script>

<template>
  <div class="log">
    <div v-for="line in lines" :key="line.id" class="line">{{ line.text }}</div>
  </div>
</template>
