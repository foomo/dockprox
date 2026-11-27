<script setup lang="ts">
// SchemaForm renders the fields of an object schema and writes edits into
// the draft at path. It renders every value as text (no v-html).
import { computed } from "vue";
import { type Config, type FieldError, type Path, errorsAt, getPath, setPath } from "./draft";
import { type Schema, fields, hintOf, labelOf } from "./schema";

const props = defineProps<{
  root: Schema;
  schema: Schema;
  cfg: Config;
  path: Path;
  errors: FieldError[];
  upstreamNames: string[];
  // type limits the fields to those whose x-types include it.
  type?: string;
  omit?: string[];
}>();

const rows = computed(() => fields(props.root, props.schema, { type: props.type, omit: props.omit }));

function at(name: string): Path {
  return [...props.path, name];
}

function value(name: string): any {
  return getPath(props.cfg, at(name));
}

function set(name: string, v: unknown): void {
  setPath(props.cfg, at(name), v);
}

function setInt(name: string, s: string): void {
  set(name, s === "" ? undefined : Number.parseInt(s, 10));
}

function setItem(name: string, i: number, v: string): void {
  const list = [...(value(name) ?? [])];
  list[i] = v;
  set(name, list);
}

function removeItem(name: string, i: number): void {
  const list = [...(value(name) ?? [])];
  list.splice(i, 1);
  set(name, list);
}

function addItem(name: string): void {
  set(name, [...(value(name) ?? []), ""]);
}

function pathKey(name: string): string {
  return at(name).join(".");
}

function placeholder(p: Schema): string {
  return p.default === undefined ? "" : String(p.default);
}
</script>

<template>
  <div class="form">
    <div v-for="[name, p] in rows" :key="name" class="field" :data-field="name">
      <fieldset v-if="p.type === 'object'">
        <legend>{{ labelOf(name) }}</legend>
        <SchemaForm
          :root="root"
          :schema="p"
          :cfg="cfg"
          :path="at(name)"
          :errors="errors"
          :upstream-names="upstreamNames"
        />
      </fieldset>

      <template v-else>
        <div class="field-row">
          <div class="field-text">
            <label :for="pathKey(name)">{{ labelOf(name) }}</label>
            <p v-if="p['x-secret']" class="hint">A value or a secret reference (op://…, keychain://…); saved as written.</p>
            <p v-else-if="p.description" class="hint">{{ hintOf(p.description) }}</p>
          </div>

          <div class="field-control">
            <input
              v-if="p.type === 'boolean'"
              :id="pathKey(name)"
              class="switch"
              type="checkbox"
              role="switch"
              :checked="!!value(name)"
              @change="set(name, ($event.target as HTMLInputElement).checked)"
            >

            <select
              v-else-if="p['x-ref'] === 'upstreams'"
              :id="pathKey(name)"
              :value="value(name) ?? ''"
              @change="set(name, ($event.target as HTMLSelectElement).value)"
            >
              <option value="">None</option>
              <option v-for="u in upstreamNames" :key="u" :value="u">{{ u }}</option>
              <option v-if="value(name) && !upstreamNames.includes(value(name))" :value="value(name)">{{ value(name) }} (unknown)</option>
            </select>

            <select
              v-else-if="p.enum"
              :id="pathKey(name)"
              :value="value(name) ?? ''"
              @change="set(name, ($event.target as HTMLSelectElement).value)"
            >
              <option value="">{{ p.default === undefined ? "None" : `Default (${p.default})` }}</option>
              <option v-for="e in p.enum" :key="String(e)" :value="e">{{ e }}</option>
            </select>

            <input
              v-else-if="p.type === 'integer'"
              :id="pathKey(name)"
              type="number"
              :value="value(name) ?? ''"
              :placeholder="placeholder(p)"
              @input="setInt(name, ($event.target as HTMLInputElement).value)"
            >

            <div v-else-if="p.type === 'array'" :id="pathKey(name)" class="list">
              <div v-for="(item, i) in value(name) ?? []" :key="i" class="item">
                <input type="text" :value="item" @input="setItem(name, i, ($event.target as HTMLInputElement).value)">
                <button type="button" class="icon" title="Remove" :aria-label="`Remove ${item}`" @click="removeItem(name, i)">−</button>
              </div>
              <button type="button" @click="addItem(name)">Add</button>
            </div>

            <input
              v-else
              :id="pathKey(name)"
              type="text"
              :value="value(name) ?? ''"
              :placeholder="placeholder(p)"
              autocomplete="off"
              spellcheck="false"
              @input="set(name, ($event.target as HTMLInputElement).value)"
            >
          </div>
        </div>
        <p v-for="msg in errorsAt(errors, at(name))" :key="msg" class="error">{{ msg }}</p>
      </template>
    </div>
  </div>
</template>
