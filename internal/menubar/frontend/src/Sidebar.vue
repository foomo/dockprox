<script setup lang="ts">
// Sidebar holds the status card, shown on every page, and the sections.
import { computed } from "vue";
import { type Section, type Status, card, sections } from "./status";

const props = defineProps<{ status: Status | null; section: Section }>();
const emit = defineEmits<{ select: [section: Section] }>();

const c = computed(() => card(props.status));
</script>

<template>
  <aside class="sidebar">
    <div class="status-card" role="status">
      <div class="app-name">dockprox</div>
      <div class="card-state">
        <span v-if="c.alert" class="alert" role="img" aria-label="Needs attention">⚠︎</span>
        <span :title="c.title">{{ c.title }}</span>
      </div>
    </div>
    <nav aria-label="Sections">
      <button
        v-for="s in sections"
        :key="s.id"
        type="button"
        :aria-current="section === s.id ? 'page' : undefined"
        @click="emit('select', s.id)"
      >
        {{ s.label }}
      </button>
    </nav>
  </aside>
</template>
