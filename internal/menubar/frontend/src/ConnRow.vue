<script setup lang="ts">
// ConnRow is one connection or local port: name, description, state with
// its glyph, and the row's action.
import type { ConnRow } from "./connections";

defineProps<{ row: ConnRow; pending?: boolean }>();
const emit = defineEmits<{ act: [] }>();
</script>

<template>
  <div class="group-row">
    <div class="grow">
      <div class="row-title">{{ row.name }}</div>
      <div class="row-detail">{{ row.description }}</div>
      <div v-if="row.hint" class="row-detail">{{ row.hint }}</div>
    </div>
    <span class="conn-state">
      <span v-if="row.alert" class="alert" role="img" aria-label="Failed">⚠︎</span>
      <span v-else-if="row.ok" class="ok-glyph" role="img" aria-label="OK">✓</span>
      {{ row.state }}
    </span>
    <button v-if="row.action" type="button" :class="{ primary: row.action.kind === 'reviewHostKey' }" :disabled="pending" @click="emit('act')">
      {{ row.action.label }}
    </button>
    <slot />
  </div>
</template>
