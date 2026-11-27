<script setup lang="ts">
// ListPage edits an ordered list of objects, such as rules or listeners.
// With collapsible, each item shows only its header until opened.
import { computed, nextTick, reactive, toRaw } from "vue";
import Icon from "./Icon.vue";
import SchemaForm from "./SchemaForm.vue";
import { type Config, type FieldError, move, pathString } from "./draft";
import { type Schema, def } from "./schema";

const props = defineProps<{
  root: Schema;
  cfg: Config;
  errors: FieldError[];
  // field is the config key ("rules"); item the definition ("Rule").
  field: string;
  item: string;
  collapsible?: boolean;
  // unordered lists (listeners) add new items first and have no move
  // buttons; an ordered one (rules) adds last, at the lowest precedence.
  unordered?: boolean;
  addLabel?: string;
  // summary names a collapsed item.
  summary?: (item: any) => string;
}>();

const schema = computed(() => def(props.root, props.item));
const list = computed<any[]>(() => props.cfg[props.field] ?? []);
const names = computed(() => Object.keys(props.cfg.upstreams ?? {}));
// open holds the opened items by identity, so moving keeps them open.
const open = reactive(new WeakSet<object>());
const ids = new WeakMap<object, number>();
let nextId = 0;

function key(it: object): number {
  const raw = toRaw(it);
  if (!ids.has(raw)) ids.set(raw, nextId++);
  return ids.get(raw) ?? 0;
}

function isOpen(it: object): boolean {
  return !props.collapsible || open.has(toRaw(it));
}

function toggle(it: object, e?: Event): void {
  if ((e?.target as Element | null)?.closest("button:not(.disclosure), input, select")) return;
  const raw = toRaw(it);
  if (open.has(raw)) open.delete(raw);
  else open.add(raw);
}

function issues(i: number): number {
  const p = pathString([props.field, i]);
  return props.errors.filter((e) => e.path === p || e.path.startsWith(`${p}.`)).length;
}

async function add(): Promise<void> {
  const item = {};
  props.cfg[props.field] = props.unordered ? [item, ...list.value] : [...list.value, item];
  open.add(toRaw(item));
  await nextTick();
  document.querySelector(`[data-item="${key(props.unordered ? list.value[0] : list.value[list.value.length - 1])}"]`)?.scrollIntoView({ block: "nearest" });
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
    <div class="list-actions">
      <button type="button" class="add" @click="add">{{ addLabel ?? "Add" }}</button>
    </div>
    <div v-for="(it, i) in list" :key="key(it)" class="card" :class="{ collapsed: !isOpen(it) }" :data-item="key(it)">
      <div v-if="collapsible" class="card-head" @click="toggle(it, $event)">
        <button
          type="button"
          class="disclosure"
          :aria-expanded="isOpen(it)"
          :aria-label="isOpen(it) ? 'Collapse' : 'Expand'"
        >
          <Icon name="chevron" />
        </button>
        <div class="grow">
          <slot name="head" :item="it" :index="i">
            <div class="row-title">{{ summary ? summary(it) : `${i + 1}` }}</div>
          </slot>
        </div>
        <span v-if="issues(i)" class="issues"><span class="alert" role="img" aria-label="Errors">⚠︎</span>{{ issues(i) }}</span>
        <template v-if="!unordered">
          <button type="button" class="icon" title="Move up" aria-label="Move up" :disabled="i === 0" @click="move(list, i, -1)">↑</button>
          <button type="button" class="icon" title="Move down" aria-label="Move down" :disabled="i === list.length - 1" @click="move(list, i, 1)">↓</button>
        </template>
      </div>
      <slot v-else name="head" :item="it" :index="i" />
      <template v-if="isOpen(it)">
        <div class="row">
          <template v-if="!collapsible">
            <span class="index">{{ i + 1 }}</span>
            <button type="button" title="Move up" :disabled="i === 0" @click="move(list, i, -1)">↑</button>
            <button type="button" title="Move down" :disabled="i === list.length - 1" @click="move(list, i, 1)">↓</button>
          </template>
          <button type="button" class="remove" @click="remove(i)">Remove</button>
        </div>
        <SchemaForm :root="root" :schema="schema" :cfg="cfg" :path="[field, i]" :errors="errors" :upstream-names="names" />
      </template>
    </div>
  </section>
</template>
