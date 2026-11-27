<script setup lang="ts">
// UpstreamsPage edits the upstreams as named cards. Switching an
// upstream's type drops the fields that do not apply to the new type.
import { computed, ref } from "vue";
import SchemaForm from "./SchemaForm.vue";
import { type Config, type FieldError, errorsAt, newName, renameUpstream } from "./draft";
import { type Schema, def, switchType } from "./schema";

const props = defineProps<{
  root: Schema;
  cfg: Config;
  errors: FieldError[];
  renames: Record<string, string>;
  // fileNames are the upstream names in the file the draft was loaded from.
  fileNames: string[];
}>();

const upstream = computed(() => def(props.root, "Upstream"));
const types = computed(() => (upstream.value.properties?.type?.enum ?? []).map(String));
const names = computed(() => Object.keys(props.cfg.upstreams ?? {}));
const renameErr = ref<Record<string, string>>({});

function rename(from: string, to: string): void {
  const err = renameUpstream(props.cfg, props.renames, props.fileNames, from, to);
  renameErr.value = err ? { [from]: err } : {};
}

function setType(name: string, type: string): void {
  props.cfg.upstreams[name] = switchType(props.root, props.cfg.upstreams[name], type);
}

function add(): void {
  props.cfg.upstreams = { ...(props.cfg.upstreams ?? {}), [newName(names.value, "upstream")]: { type: "socks5" } };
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
    <div v-for="name in names" :key="name" class="card" :data-upstream="name">
      <slot name="head" :upstream="name" />
      <div class="row">
        <label>name
          <input
            type="text"
            class="name"
            :value="name"
            spellcheck="false"
            @change="rename(name, ($event.target as HTMLInputElement).value)"
          >
        </label>
        <label>type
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
    </div>
    <button type="button" class="add" @click="add">Add upstream</button>
  </section>
</template>
