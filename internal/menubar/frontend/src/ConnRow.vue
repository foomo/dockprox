<script setup lang="ts">
// ConnRow is one connection or local port: name, description, state with
// its glyph, and the row's action. A failed row's state opens its failure
// sheet, as does its Fix… button.
import type { ConnRow } from "./connections";

defineProps<{ row: ConnRow; pending?: boolean }>();
const emit = defineEmits<{ act: []; details: [] }>();
</script>

<template>
  <div class="group-row">
    <div class="grow">
      <div class="row-title">{{ row.name }}</div>
      <div class="row-detail">{{ row.description }}</div>
    </div>
    <button v-if="row.failure" type="button" class="link conn-state failed" :title="row.failure.message" @click="emit('details')">
      <span class="alert" aria-hidden="true">⚠︎</span>{{ row.state }}
    </button>
    <span v-else class="conn-state">
      <span v-if="row.alert" class="alert" role="img" aria-label="Failed">⚠︎</span>
      <span v-else-if="row.ok" class="ok-glyph" role="img" aria-label="OK">✓</span>
      {{ row.state }}
    </span>
    <button
      v-if="row.action"
      type="button"
      :class="{ primary: row.action.kind === 'reviewHostKey' || row.action.kind === 'fix' }"
      :disabled="pending"
      @click="row.action.kind === 'fix' ? emit('details') : emit('act')"
    >
      {{ row.action.label }}
    </button>
    <slot />
  </div>
</template>
