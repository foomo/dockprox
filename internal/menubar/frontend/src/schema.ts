// Helpers that read the config's JSON schema (pkg/config.Schema). The
// schema only drives the layout; the Go side validates.

export type Schema = {
  type?: string;
  enum?: (string | number)[];
  default?: unknown;
  description?: string;
  properties?: Record<string, Schema>;
  items?: Schema;
  additionalProperties?: Schema | boolean;
  required?: string[];
  $ref?: string;
  $defs?: Record<string, Schema>;
  "x-types"?: string[];
  "x-ref"?: string;
  "x-secret"?: boolean;
};

// resolve follows a $ref into root.$defs; keys next to the $ref (such as
// x-types) win.
export function resolve(root: Schema, s: Schema): Schema {
  if (!s.$ref) {
    return s;
  }

  const name = s.$ref.replace("#/$defs/", "");
  const { $ref: _, ...rest } = s;

  return { ...resolve(root, root.$defs?.[name] ?? {}), ...rest };
}

// def returns a definition by name, such as "Upstream".
export function def(root: Schema, name: string): Schema {
  return resolve(root, { $ref: `#/$defs/${name}` });
}

// appliesTo reports whether a property applies to an upstream type: a
// property without x-types applies to all.
export function appliesTo(prop: Schema, type: string | undefined): boolean {
  const types = prop["x-types"];

  return !types || (type !== undefined && types.includes(type));
}

// fields lists an object schema's properties in order, without omit and,
// when type is given, without those that do not apply to it.
export function fields(
  root: Schema,
  s: Schema,
  opts: { type?: string; omit?: string[] } = {},
): [string, Schema][] {
  return Object.entries(s.properties ?? {})
    .filter(([name, p]) => !opts.omit?.includes(name) && (opts.type === undefined || appliesTo(p, opts.type)))
    .map(([name, p]) => [name, resolve(root, p)]);
}

// switchType returns the upstream with the new type and without the
// fields that do not apply to it, so no hidden value is validated or
// written.
export function switchType(root: Schema, upstream: Record<string, unknown>, type: string): Record<string, unknown> {
  const props = def(root, "Upstream").properties ?? {};
  const out: Record<string, unknown> = { type };

  for (const [k, v] of Object.entries(upstream)) {
    if (k !== "type" && props[k] && appliesTo(props[k], type)) {
      out[k] = v;
    }
  }

  return out;
}

// acronyms are written in capitals in labels.
const acronyms = new Set(["dns", "url", "tls", "ca", "ssh", "id", "tcp", "http", "socks5"]);

// labelOf turns a config key into a label: "keyFilePassphrase" reads
// "Key file passphrase", "caFile" reads "CA file".
export function labelOf(key: string): string {
  const words = key.replace(/([a-z0-9])([A-Z])/g, "$1 $2").toLowerCase().split(" ");
  const out = words.map((w) => (acronyms.has(w) ? w.toUpperCase() : w));
  const first = out[0] ?? "";
  out[0] = first === first.toUpperCase() ? first : first.charAt(0).toUpperCase() + first.slice(1);
  return out.join(" ");
}

// hintOf turns a schema description into a hint: without the "ssh:"-style
// type prefix, starting with a capital.
export function hintOf(description: string): string {
  const s = description.replace(/^[a-z0-9]+: /, "");
  return s.charAt(0).toUpperCase() + s.slice(1);
}
