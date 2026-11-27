<script setup lang="ts">
// Sidebar holds the status card, shown on every page, and the sections.
import { computed } from "vue";
import Icon from "./Icon.vue";
import { type Section, type Status, card, sections } from "./status";

const props = defineProps<{ status: Status | null; section: Section; version?: string }>();
const emit = defineEmits<{ select: [section: Section] }>();

const c = computed(() => card(props.status));
const tints: Record<Section, string> = {
  overview: "var(--blue)",
  routes: "var(--green)",
  connections: "var(--orange)",
  ports: "var(--purple)",
  settings: "var(--gray)",
};
</script>

<template>
  <aside class="sidebar">
    <div class="status-card" role="status">
      <div class="app-icon"><Icon name="route" /></div>
      <div class="grow">
        <div class="app-name">dockprox</div>
        <div class="card-state">
          <span class="dot" :class="status?.state" aria-hidden="true" />
          <span v-if="c.alert" class="alert" role="img" aria-label="Needs attention">⚠︎</span>
          <span :title="c.title">{{ c.title }}</span>
        </div>
      </div>
    </div>
    <nav aria-label="Sections">
      <button
        v-for="s in sections"
        :key="s.id"
        type="button"
        class="nav-item"
        :aria-current="section === s.id ? 'page' : undefined"
        @click="emit('select', s.id)"
      >
        <span class="nav-icon" :style="{ background: tints[s.id] }"><Icon :name="s.id" /></span>
        {{ s.label }}
      </button>
    </nav>
    <div v-if="version" class="version selectable">Version {{ version }}</div>
  </aside>
</template>
