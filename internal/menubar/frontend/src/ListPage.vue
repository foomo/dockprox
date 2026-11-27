<script setup lang="ts">
// ListPage edits an ordered list of objects, such as rules or listeners.
import { computed } from "vue";
import SchemaForm from "./SchemaForm.vue";
import { type Config, type FieldError, move } from "./draft";
import { type Schema, def } from "./schema";

const props = defineProps<{
  root: Schema;
  cfg: Config;
  errors: FieldError[];
  // field is the config key ("rules"); item the definition ("Rule").
  field: string;
  item: string;
}>();

const schema = computed(() => def(props.root, props.item));
const list = computed<any[]>(() => props.cfg[props.field] ?? []);
const names = computed(() => Object.keys(props.cfg.upstreams ?? {}));

function add(): void {
  props.cfg[props.field] = [...list.value, {}];
}

function remove(i: number): void {
  const next = [...list.value];
  next.splice(i, 1);

  if (next.length === 0) {
    delete props.cfg[props.field];
  } else {
    props.cfg[props.field] = next;
  }
}
</script>

<template>
  <section>
    <div v-for="(it, i) in list" :key="i" class="card">
      <slot name="head" :item="it" :index="i" />
      <div class="row">
        <span class="index">{{ i + 1 }}</span>
        <button type="button" title="Move up" :disabled="i === 0" @click="move(list, i, -1)">↑</button>
        <button type="button" title="Move down" :disabled="i === list.length - 1" @click="move(list, i, 1)">↓</button>
        <button type="button" class="remove" @click="remove(i)">Remove</button>
      </div>
      <SchemaForm :root="root" :schema="schema" :cfg="cfg" :path="[field, i]" :errors="errors" :upstream-names="names" />
    </div>
    <button type="button" class="add" @click="add">Add</button>
  </section>
</template>
