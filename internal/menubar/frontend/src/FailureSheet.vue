<script setup lang="ts">
// FailureSheet says why a connection or local port failed and how to fix
// it, with the raw error tucked under Show error.
import { ref } from "vue";
import type { FailureView } from "./connections";

defineProps<{ view: FailureView; busy: boolean; copied: boolean }>();
const emit = defineEmits<{ fix: []; close: [] }>();

const errorCopied = ref(false);

async function copyError(detail: string): Promise<void> {
  await navigator.clipboard?.writeText(detail);
  errorCopied.value = true;
}
</script>

<template>
  <div class="dialog" @keydown.esc="emit('close')">
    <div class="panel sheet" role="alertdialog" aria-modal="true" aria-labelledby="fail-title" aria-describedby="fail-message">
      <h2 id="fail-title">{{ view.title }}</h2>
      <p id="fail-message">{{ view.message }}</p>
      <ol v-if="view.steps.length > 1" class="failure-steps">
        <li v-for="s in view.steps" :key="s">{{ s }}</li>
      </ol>
      <p v-else-if="view.steps.length">{{ view.steps[0] }}</p>
      <p v-if="view.note" class="failure-note">{{ view.note }}</p>
      <details v-if="view.detail">
        <summary>Show error</summary>
        <pre class="snippet">{{ view.detail }}</pre>
      </details>
      <div class="row end">
        <button v-if="view.detail" type="button" @click="copyError(view.detail)">{{ errorCopied ? "Copied" : "Copy error" }}</button>
        <span class="spacer" />
        <button type="button" @click="emit('close')">Close</button>
        <button type="button" class="primary" :disabled="busy" @click="emit('fix')">
          <template v-if="busy"><span class="spinner" aria-hidden="true" />{{ view.fix.label }}</template>
          <template v-else>{{ copied ? "Copied" : view.fix.label }}</template>
        </button>
      </div>
    </div>
  </div>
</template>
