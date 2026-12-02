<script setup lang="ts">
// UpstreamsPage edits the upstreams as named cards. Switching an
// upstream's type drops the fields that do not apply to the new type.
// With collapsible, each card shows only its header until opened.
import { computed, nextTick, reactive, ref } from "vue";
import Icon from "./Icon.vue";
import SchemaForm from "./SchemaForm.vue";
import { typeLabels } from "./check";
import { type Config, type FieldError, errorsAt, newName, renameUpstream } from "./draft";
import { type Schema, def, switchType } from "./schema";

const props = defineProps<{
  root: Schema;
  cfg: Config;
  errors: FieldError[];
  renames: Record<string, string>;
  // fileNames are the upstream names in the file the draft was loaded from.
  fileNames: string[];
  collapsible?: boolean;
}>();

const open = reactive(new Set<string>());

function isOpen(name: string): boolean {
  return !props.collapsible || open.has(name);
}

function toggle(name: string, e?: Event): void {
  if ((e?.target as Element | null)?.closest("button:not(.disclosure), input, select")) return;
  if (open.has(name)) open.delete(name);
  else open.add(name);
}

function issues(name: string): number {
  const p = `upstreams.${name}`;
  return props.errors.filter((e) => e.path === p || e.path.startsWith(`${p}.`)).length;
}

const upstream = computed(() => def(props.root, "Upstream"));
const types = computed(() => (upstream.value.properties?.type?.enum ?? []).map(String));
const names = computed(() => Object.keys(props.cfg.upstreams ?? {}));
const renameErr = ref<Record<string, string>>({});

function rename(from: string, to: string): void {
  const err = renameUpstream(props.cfg, props.renames, props.fileNames, from, to);
  renameErr.value = err ? { [from]: err } : {};
  if (!err && open.delete(from)) open.add(to);
}

function setType(name: string, type: string): void {
  props.cfg.upstreams[name] = switchType(props.root, props.cfg.upstreams[name], type);
}

// add puts a new upstream first, opened, ready to fill in.
async function add(): Promise<void> {
  const name = newName(names.value, "upstream");
  props.cfg.upstreams = { [name]: { type: "socks5" }, ...(props.cfg.upstreams ?? {}) };
  open.add(name);
  await nextTick();
  document.querySelector<HTMLInputElement>(`[data-upstream="${name}"] input.name`)?.select();
}

function remove(name: string): void {
  const { [name]: _, ...rest } = props.cfg.upstreams;
  props.cfg.upstreams = rest;

  for (const o of Object.keys(props.renames)) {
    if (props.renames[o] === name) delete props.renames[o];
  }
}
</script>

<template>
  <section>
    <div class="list-actions">
      <button type="button" class="add" @click="add">Add connection</button>
    </div>
    <div v-for="name in names" :key="name" class="card" :class="{ collapsed: !isOpen(name) }" :data-upstream="name">
      <div v-if="collapsible" class="card-head" @click="toggle(name, $event)">
        <button
          type="button"
          class="disclosure"
          :aria-expanded="isOpen(name)"
          :aria-label="isOpen(name) ? 'Collapse' : 'Expand'"
        >
          <Icon name="chevron" />
        </button>
        <div class="grow">
          <slot name="head" :upstream="name">
            <div class="row-title">{{ name }}</div>
            <div class="row-detail">{{ typeLabels[cfg.upstreams[name].type] ?? cfg.upstreams[name].type }}</div>
          </slot>
        </div>
        <span v-if="issues(name)" class="issues"><span class="alert" role="img" aria-label="Errors">⚠︎</span>{{ issues(name) }}</span>
      </div>
      <slot v-else name="head" :upstream="name" />
      <template v-if="isOpen(name)">
        <div class="row">
          <label>Name
            <input
              type="text"
              class="name"
              :value="name"
              spellcheck="false"
              @change="rename(name, ($event.target as HTMLInputElement).value)"
            >
          </label>
          <label>Type
            <select class="type" :value="cfg.upstreams[name].type ?? ''" @change="setType(name, ($event.target as HTMLSelectElement).value)">
              <option v-for="t in types" :key="t" :value="t">{{ t }}</option>
            </select>
          </label>
          <button type="button" class="remove" @click="remove(name)">Remove</button>
        </div>
        <p v-if="renameErr[name]" class="error">{{ renameErr[name] }}</p>
        <p v-for="msg in errorsAt(errors, ['upstreams', name])" :key="msg" class="error">{{ msg }}</p>
        <p v-for="msg in errorsAt(errors, ['upstreams', name, 'type'])" :key="msg" class="error">{{ msg }}</p>
        <SchemaForm
          :root="root"
          :schema="upstream"
          :cfg="cfg"
          :path="['upstreams', name]"
          :errors="errors"
          :upstream-names="names.filter((n) => n !== name)"
          :type="cfg.upstreams[name].type ?? ''"
          :omit="['type']"
        />
      </template>
    </div>
  </section>
</template>
