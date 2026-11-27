<script setup lang="ts">
// Icon draws a line symbol in the current text color.
import { computed } from "vue";

const paths: Record<string, string[]> = {
  overview: ["M12 14l4-4", "M3.34 19a10 10 0 1 1 17.32 0"],
  routes: ["M16 3h5v5", "M8 3H3v5", "M12 22v-8.3a4 4 0 0 0-1.17-2.87L3 3", "M15 9l6-6"],
  connections: [
    "M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71",
    "M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71",
  ],
  ports: ["M12 22v-5", "M9 8V2", "M15 8V2", "M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8z"],
  settings: ["M4 21v-7", "M4 10V3", "M12 21v-9", "M12 8V3", "M20 21v-5", "M20 12V3", "M1 14h6", "M9 8h6", "M17 16h6"],
  chevron: ["M9 6l6 6-6 6"],
  power: ["M12 2v10", "M18.36 6.64a9 9 0 1 1-12.73 0"],
  route: ["M6 19a3 3 0 1 0 0-6 3 3 0 0 0 0 6z", "M18 11a3 3 0 1 0 0-6 3 3 0 0 0 0 6z", "M9 16h3a4 4 0 0 0 4-4V11"],
};

const props = defineProps<{ name: string }>();
const d = computed(() => paths[props.name] ?? []);
</script>

<template>
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path v-for="p in d" :key="p" :d="p" />
  </svg>
</template>
