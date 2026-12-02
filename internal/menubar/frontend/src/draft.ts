// Edits of the draft config. A field the user clears is removed, and an
// object left empty is removed with it, so the file gets only what the
// user set.

export type Path = (string | number)[];
export type Config = Record<string, any>;

export type FieldError = { path: string; message: string };

// pathString renders a path the way the Go validation does:
// "upstreams.vpn.server", "rules[2].upstream".
export function pathString(path: Path): string {
  return path.reduce<string>((acc, p) => (typeof p === "number" ? `${acc}[${p}]` : acc ? `${acc}.${p}` : p), "");
}

export function getPath(obj: any, path: Path): any {
  return path.reduce((o, p) => (o == null ? undefined : o[p]), obj);
}

export function isEmpty(v: unknown): boolean {
  return (
    v === undefined ||
    v === null ||
    v === "" ||
    v === false ||
    (typeof v === "number" && Number.isNaN(v)) ||
    (Array.isArray(v) && v.length === 0) ||
    (typeof v === "object" && !Array.isArray(v) && Object.keys(v as object).length === 0)
  );
}

// setPath sets the value at path, creating objects on the way. An empty
// value removes the key, and every object it leaves empty; items of a
// list stay.
export function setPath(root: Config, path: Path, value: unknown): void {
  const parents: any[] = [root];
  let o: any = root;

  for (const p of path.slice(0, -1)) {
    if (o[p] == null) {
      if (isEmpty(value)) {
        return;
      }
      o[p] = {};
    }
    o = o[p];
    parents.push(o);
  }

  const last = path[path.length - 1];
  if (isEmpty(value)) {
    delete o[last];
  } else {
    o[last] = value;
  }

  for (let i = path.length - 1; i > 0; i--) {
    const parent = parents[i - 1];
    const child = parents[i];
    if (typeof path[i - 1] === "string" && !Array.isArray(child) && isEmpty(child) && !Array.isArray(parent)) {
      delete parent[path[i - 1]];
    } else {
      break;
    }
  }
}

// errorsAt returns the messages of the errors for exactly path.
export function errorsAt(errors: FieldError[], path: Path): string[] {
  const p = pathString(path);

  return errors.filter((e) => e.path === p).map((e) => e.message);
}

// renameUpstream renames an upstream in the draft: its key keeps its
// position, every rule, listener and via that names it follows, and
// renames (original name to current name) records it for upstreams that
// are in the file (fileNames). Renaming back to the original name removes
// the entry. It returns an error message, or "".
export function renameUpstream(
  cfg: Config,
  renames: Record<string, string>,
  fileNames: string[],
  from: string,
  to: string,
): string {
  to = to.trim();
  if (to === from) {
    return "";
  }
  if (to === "") {
    return "name required";
  }

  const ups: Record<string, any> = cfg.upstreams ?? {};
  if (to in ups) {
    return `name "${to}" is already in use`;
  }

  cfg.upstreams = Object.fromEntries(Object.entries(ups).map(([k, v]) => [k === from ? to : k, v]));

  for (const r of cfg.rules ?? []) {
    if (r.upstream === from) r.upstream = to;
  }
  for (const l of cfg.listeners ?? []) {
    if (l.upstream === from) l.upstream = to;
  }
  for (const u of Object.values(cfg.upstreams) as any[]) {
    if (u.via === from) u.via = to;
  }

  const original = Object.keys(renames).find((o) => renames[o] === from) ?? from;
  if (original === to || !fileNames.includes(original)) {
    delete renames[original];
  } else {
    renames[original] = to;
  }

  return "";
}

// move moves list[i] by delta, if the target is in range.
export function move<T>(list: T[], i: number, delta: number): void {
  const j = i + delta;
  if (j < 0 || j >= list.length) {
    return;
  }
  [list[i], list[j]] = [list[j], list[i]];
}

// newName returns "base", or "base2", "base3"… if taken.
export function newName(taken: string[], base: string): string {
  if (!taken.includes(base)) {
    return base;
  }
  for (let i = 2; ; i++) {
    if (!taken.includes(`${base}${i}`)) return `${base}${i}`;
  }
}
