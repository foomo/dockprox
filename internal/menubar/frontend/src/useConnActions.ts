// useConnActions runs a connection or local port row's action, including
// the host-key review of a connection that failed on its host key.
import { inject, ref, watch } from "vue";
import { ConfigService, ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { HostKeyView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import type { ConnAction } from "./connections";
import type { Draft } from "./useDraft";

export type HostKeyReview = { upstream: string; hostKey: HostKeyView; changed: boolean; busy: boolean };

export function useConnActions() {
  const d = inject<Draft>("draft");
  const pending = ref<Record<string, boolean>>({});
  const failed = ref("");
  const sheet = ref<HostKeyReview | null>(null);

  async function call(name: string, fn: () => Promise<void>): Promise<void> {
    // The first press switches the row; a second is a no-op.
    if (pending.value[name]) return;
    pending.value[name] = true;
    failed.value = "";
    try {
      await fn();
    } catch (e) {
      failed.value = String(e);
    } finally {
      pending.value[name] = false;
    }
  }

  function act(name: string, kind: ConnAction, hostKey?: HostKeyView, changed = false): Promise<void> {
    switch (kind) {
      case "connect":
        return call(name, () => ControlService.ConnectUpstream(name));
      case "disconnect":
        return call(name, () => ControlService.DisconnectUpstream(name));
      case "start":
        return call(name, () => ControlService.StartTunnel(name));
      case "stop":
        return call(name, () => ControlService.StopTunnel(name));
      case "reviewHostKey":
        if (hostKey) sheet.value = { upstream: name, hostKey, changed, busy: false };
        return Promise.resolve();
    }
  }

  // trust pins the reviewed key, then connects once it is applied.
  async function trust(): Promise<void> {
    const s = sheet.value;
    if (!s || !d) return;
    s.busy = true;
    if (!(await d.pinHostKey(s.upstream, s.hostKey.fingerprint))) {
      s.busy = false;
      return;
    }
    const connect = () => {
      sheet.value = null;
      void act(s.upstream, "connect");
    };
    if (!d.waiting.value) return connect();
    const stop = watch(d.waiting, (w) => {
      if (w) return;
      stop();
      connect();
    });
  }

  async function openConfig(): Promise<void> {
    sheet.value = null;
    await ConfigService.OpenConfigFile();
  }

  return { pending, failed, sheet, act, trust, openConfig };
}
