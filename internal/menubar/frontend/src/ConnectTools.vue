<script setup lang="ts">
// ConnectTools shows how to point each kind of tool at dockprox, as
// snippets to copy. Nothing is written for the user.
import { computed, ref } from "vue";
import { toolTabs } from "./tools";

const props = defineProps<{ listen: string }>();
const emit = defineEmits<{ close: [] }>();

const tabs = computed(() => toolTabs(props.listen));
const active = ref("terminal");
const tab = computed(() => tabs.value.find((t) => t.id === active.value) ?? tabs.value[0]);
const copied = ref("");

async function copy(): Promise<void> {
  if (!tab.value) return;
  await navigator.clipboard?.writeText(tab.value.snippet);
  copied.value = tab.value.id;
}
</script>

<template>
  <div class="dialog" @keydown.esc="emit('close')">
    <div class="panel sheet tools" role="dialog" aria-modal="true" aria-labelledby="tools-title">
      <h2 id="tools-title">Connect your tools</h2>
      <p v-if="!tab" class="muted">dockprox has no listen address yet. Start it first.</p>
      <template v-else>
        <div class="tabs" role="tablist">
          <button
            v-for="t in tabs"
            :key="t.id"
            type="button"
            role="tab"
            :aria-selected="t.id === tab.id"
            @click="active = t.id; copied = ''"
          >
            {{ t.label }}
          </button>
        </div>
        <div role="tabpanel">
          <p>{{ tab.why }}</p>
          <pre class="snippet">{{ tab.snippet }}</pre>
          <p v-if="tab.note" class="muted">{{ tab.note }}</p>
        </div>
      </template>
      <div class="row end">
        <span v-if="copied" class="muted" aria-live="polite">Copied</span>
        <button v-if="tab" type="button" @click="copy">Copy</button>
        <button type="button" class="primary" @click="emit('close')">Done</button>
      </div>
    </div>
  </div>
</template>
