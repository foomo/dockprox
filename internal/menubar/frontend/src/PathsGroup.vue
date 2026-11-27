<script setup lang="ts">
// PathsGroup is "Where traffic goes": one read-only row per path, Direct
// last. Routes are edited on the Routes page.
import { computed } from "vue";
import type { PathView, StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { pathRows } from "./connections";
import type { Section } from "./status";

const props = defineProps<{ status: StatusView; paths: PathView[] }>();
const emit = defineEmits<{ navigate: [section: Section] }>();

const failed = computed(() => new Set(props.status.upstreams.filter((u) => u.failure).map((u) => u.name)));
const rows = computed(() => pathRows(props.paths, failed.value));
</script>

<template>
  <div class="group-head">
    <h2>Where traffic goes</h2>
    <span class="caption" />
    <button type="button" class="link" @click="emit('navigate', 'routes')">Open Routes</button>
  </div>
  <section class="group">
    <div v-for="r in [...rows.shown, rows.direct]" :key="r.title" class="group-row">
      <div class="grow">
        <div class="row-title">
          <span v-if="r.alert" class="alert" role="img" aria-label="Connection failed">⚠︎</span>{{ r.title }}
        </div>
        <div class="row-detail">{{ r.hosts }}</div>
      </div>
      <span class="muted">{{ r.count }}</span>
    </div>
    <div v-if="rows.more" class="group-row">
      <button type="button" class="link" @click="emit('navigate', 'routes')">and {{ rows.more }} more paths · Open Routes</button>
    </div>
  </section>
</template>
