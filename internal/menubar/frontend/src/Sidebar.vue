<script setup lang="ts">
// Sidebar holds the status card, shown on every page, the sections and,
// at the bottom, the version and the Settings cog.
import { computed } from "vue";
import Icon from "./Icon.vue";
import { type Section, type Status, card, sections } from "./status";

const props = defineProps<{ status: Status | null; section: Section; version?: string }>();
const emit = defineEmits<{ select: [section: Section] }>();

const c = computed(() => card(props.status));
const tints: Record<Section, string> = {
  map: "var(--teal)",
  overview: "var(--blue)",
  routes: "var(--green)",
  connections: "var(--orange)",
  ports: "var(--purple)",
  chrome: "var(--teal)",
  logs: "var(--indigo)",
  settings: "var(--gray)",
};
</script>

<template>
  <aside class="sidebar">
    <div class="status-card" role="status">
      <img class="app-icon" src="./assets/logo.png" alt="" />
      <div class="grow">
        <div class="app-name">Dockprox</div>
        <div class="card-state">
          <span class="dot" :class="status?.state" aria-hidden="true" />
          <span v-if="c.alert" class="alert" role="img" aria-label="Needs attention">⚠︎</span>
          <span :title="c.title">{{ c.title }}</span>
        </div>
      </div>
    </div>
    <nav aria-label="Sections">
      <template v-for="s in sections.filter((x) => x.id !== 'settings')" :key="s.id">
        <hr v-if="s.id === 'routes' || s.id === 'chrome'" class="nav-sep">
        <button
          type="button"
          class="nav-item"
          :aria-current="section === s.id ? 'page' : undefined"
          @click="emit('select', s.id)"
        >
          <span class="nav-icon" :style="{ background: tints[s.id] }"><Icon :name="s.id" /></span>
          {{ s.label }}
        </button>
      </template>
    </nav>
    <div class="sidebar-foot">
      <span class="version selectable">{{ version }}</span>
      <button
        type="button"
        class="cog"
        title="Settings"
        aria-label="Settings"
        :aria-current="section === 'settings' ? 'page' : undefined"
        @click="emit('select', 'settings')"
      >
        <Icon name="settings" />
      </button>
    </div>
  </aside>
</template>
