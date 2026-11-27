// useDraft holds the config the window edits: it loads the config file as
// a draft, validates it as it changes, and saves it through the
// ConfigService. The watcher applies a saved file; config:changed reports
// the result.
import { Events } from "@wailsio/runtime";
import { computed, onMounted, onUnmounted, reactive, ref, watch } from "vue";
import { ConfigService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { Applied, CostItem } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import type { Config, FieldError } from "./draft";

export type Draft = ReturnType<typeof useDraft>;

export type Confirm = { summary: string; cost: CostItem[]; stopped: boolean };

export function useDraft() {
  const cfg = ref<Config>({});
  const hash = ref("");
  const renames = reactive<Record<string, string>>({});
  const fileNames = ref<string[]>([]);
  const baseline = ref("");
  const errors = ref<FieldError[]>([]);
  const loadError = ref("");
  const banner = ref("");
  const result = ref<Applied | null>(null);
  const saveError = ref("");
  // ownHash is the hash of the file the window's last save wrote; a
  // config:changed with it is the window's own change.
  const ownHash = ref("");
  const waiting = ref(false);
  const confirm = ref<Confirm | null>(null);

  const dirty = computed(() => JSON.stringify(cfg.value) !== baseline.value || Object.keys(renames).length > 0);
  const names = computed(() => Object.keys(cfg.value.upstreams ?? {}));

  async function load(): Promise<void> {
    try {
      const d = await ConfigService.Load();
      cfg.value = (d.config as Config) ?? {};
      hash.value = d.hash;
      for (const k of Object.keys(renames)) delete renames[k];
      fileNames.value = Object.keys(cfg.value.upstreams ?? {});
      baseline.value = JSON.stringify(cfg.value);
      loadError.value = "";
      void validate();
    } catch (e) {
      loadError.value = String(e);
    }
  }

  function draft() {
    return { config: cfg.value, hash: hash.value, renames: { ...renames } };
  }

  async function validate(): Promise<void> {
    try {
      errors.value = (await ConfigService.Validate(draft())) ?? [];
    } catch (e) {
      errors.value = [{ path: "", message: String(e) }];
    }
  }

  let timer: ReturnType<typeof setTimeout> | undefined;
  watch(
    cfg,
    () => {
      clearTimeout(timer);
      timer = setTimeout(validate, 300);
    },
    { deep: true },
  );

  function reloadExternal(): void {
    if (dirty.value) {
      banner.value = "The config file changed on disk; unsaved edits were discarded.";
    }
    void load();
  }

  async function preview(): Promise<void> {
    saveError.value = "";
    try {
      const p = await ConfigService.Preview(draft());
      confirm.value = { summary: p.summary, cost: p.cost ?? [], stopped: p.stopped };
    } catch (e) {
      saveError.value = String(e);
    }
  }

  function save(ack: string[]): Promise<void> {
    return writing(async () => {
      confirm.value = null;
      saveError.value = "";
      try {
        const res = await ConfigService.Save(draft(), ack);
        if (res.errors?.length) {
          errors.value = res.errors;
          saveError.value = "Fix the errors before saving.";
        } else if (res.changedOnDisk) {
          reloadExternal();
        } else if (res.confirm?.length) {
          confirm.value = { summary: "More sessions would be cut than shown before.", cost: res.confirm, stopped: false };
        } else if (res.hash) {
          const changed = res.hash !== hash.value;
          hash.value = res.hash;
          for (const k of Object.keys(renames)) delete renames[k];
          fileNames.value = names.value;
          baseline.value = JSON.stringify(cfg.value);
          result.value = null;
          if (changed) {
            ownHash.value = res.hash;
            waiting.value = true;
          } else {
            banner.value = "Nothing to save.";
          }
        }
      } catch (e) {
        saveError.value = String(e);
      }
    });
  }

  // setLevel is the log level switch: it writes only logLevel and keeps
  // other unsaved edits.
  function setLevel(level: string): Promise<void> {
    return writing(async () => {
      try {
        const res = await ConfigService.SetLogLevel(level, hash.value);
        if (res.changedOnDisk) {
          reloadExternal();
        } else if (res.errors?.length) {
          errors.value = res.errors;
          saveError.value = "The config file has errors; fix them first.";
        } else if (res.hash) {
          hash.value = res.hash;
          ownHash.value = res.hash;
          const base = JSON.parse(baseline.value || "{}");
          base.logLevel = level;
          baseline.value = JSON.stringify(base);
          cfg.value.logLevel = level;
        }
      } catch (e) {
        saveError.value = String(e);
      }
    });
  }

  // pinHostKey trusts an ssh upstream's host key: it writes only that
  // upstream's hostKey and keeps other unsaved edits. It resolves true once
  // the file is written; waiting turns false when it is applied.
  function pinHostKey(upstream: string, fingerprint: string): Promise<boolean> {
    return writing(async () => {
      saveError.value = "";
      try {
        const res = await ConfigService.PinHostKey(upstream, fingerprint, hash.value);
        if (res.changedOnDisk) {
          reloadExternal();
          saveError.value = "The config file changed on disk; review the host key again.";
        } else if (res.errors?.length) {
          errors.value = res.errors;
          saveError.value = "The config file has errors; fix them first.";
        } else if (res.hash) {
          hash.value = res.hash;
          ownHash.value = res.hash;
          waiting.value = true;
          const base = JSON.parse(baseline.value || "{}");
          for (const c of [base, cfg.value]) {
            if (c.upstreams?.[upstream]) c.upstreams[upstream].hostKey = fingerprint;
          }
          baseline.value = JSON.stringify(base);
          return true;
        }
      } catch (e) {
        saveError.value = String(e);
      }
      return false;
    });
  }

  // whenApplied runs fn once no write is waiting to be applied.
  function whenApplied(fn: () => void): void {
    if (!waiting.value) return fn();
    const stop = watch(waiting, (w) => {
      if (w) return;
      stop();
      fn();
    });
  }

  function onApplied(a: Applied): void {
    if (a.hash === ownHash.value) {
      result.value = a;
      waiting.value = false;
    } else {
      reloadExternal();
    }
  }

  // writes counts the write calls in flight; early holds the applies that
  // arrived meanwhile.
  let writes = 0;
  let early: Applied[] = [];

  async function writing<T>(fn: () => Promise<T>): Promise<T> {
    writes++;
    try {
      return await fn();
    } finally {
      writes--;
      if (writes === 0) {
        const held = early;
        early = [];
        held.forEach(onApplied);
      }
    }
  }

  let off: (() => void) | undefined;

  onMounted(() => {
    off = Events.On("config:changed", (ev) => {
      const a = ev.data as Applied;
      // Without a watcher, a write applies before its call returns: hold
      // the result until the call has recorded its hash.
      if (writes > 0) {
        early.push(a);
      } else {
        onApplied(a);
      }
    });
    void load();
  });

  onUnmounted(() => off?.());

  return {
    cfg,
    renames,
    fileNames,
    errors,
    loadError,
    banner,
    result,
    saveError,
    waiting,
    confirm,
    dirty,
    names,
    load,
    preview,
    save,
    setLevel,
    pinHostKey,
    whenApplied,
  };
}
