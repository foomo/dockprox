// useConnActions runs a connection or local port row's action, including
// the host-key review of a connection that failed on its host key and the
// failure sheet of any other failure. retry is the action Try again runs:
// connect for connections, start for local ports.
import { inject, ref, watch } from "vue";
import { AppService, ConfigService, ControlService } from "../bindings/github.com/foomo/dockprox/internal/menubar";
import type { HostKeyView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { installCommand } from "./check";
import { type ConnAction, type ConnRow, type FailureView, callFailureView } from "./connections";
import type { Draft } from "./useDraft";

export type HostKeyReview = { upstream: string; hostKey: HostKeyView; changed: boolean; busy: boolean };

export type FailureSheet = { name: string; view: FailureView; busy: boolean; copied: boolean };

export function useConnActions(retry: ConnAction = "connect") {
  const d = inject<Draft>("draft");
  const pending = ref<Record<string, boolean>>({});
  const sheet = ref<HostKeyReview | null>(null);
  const failure = ref<FailureSheet | null>(null);

  function showFailure(name: string, view: FailureView): void {
    failure.value = { name, view, busy: false, copied: false };
  }

  async function call(name: string, kind: ConnAction, fn: () => Promise<void>): Promise<void> {
    // The first press switches the row; a second is a no-op.
    if (pending.value[name]) return;
    pending.value[name] = true;
    try {
      await fn();
    } catch (e) {
      showFailure(name, callFailureView(name, kind, String(e)));
    } finally {
      pending.value[name] = false;
    }
  }

  function act(name: string, kind: ConnAction, hostKey?: HostKeyView, changed = false): Promise<void> {
    switch (kind) {
      case "connect":
        return call(name, kind, () => ControlService.ConnectUpstream(name));
      case "disconnect":
        return call(name, kind, () => ControlService.DisconnectUpstream(name));
      case "start":
        return call(name, kind, () => ControlService.StartTunnel(name));
      case "stop":
        return call(name, kind, () => ControlService.StopTunnel(name));
      case "reviewHostKey":
        if (hostKey) sheet.value = { upstream: name, hostKey, changed, busy: false };
        return Promise.resolve();
      case "fix":
        return Promise.resolve();
    }
  }

  // details opens a failed row's failure sheet.
  function details(row: ConnRow): void {
    if (row.failure) showFailure(row.name, row.failure);
  }

  // fix runs the failure sheet's primary button.
  async function fix(): Promise<void> {
    const f = failure.value;
    if (!f) return;
    switch (f.view.fix.kind) {
      case "openPrivacy":
        failure.value = null;
        await AppService.OpenPrivacySettings().catch((e) => showFailure(f.name, { ...f.view, message: String(e) }));
        return;
      case "copyInstall":
        await navigator.clipboard?.writeText(installCommand);
        f.copied = true;
        return;
      case "installSudoers":
        f.busy = true;
        try {
          await AppService.InstallSudoers();
        } catch (e) {
          f.busy = false;
          f.view = { ...f.view, message: String(e) };
          return;
        }
        failure.value = null;
        return act(f.name, retry);
      case "retry":
        failure.value = null;
        return act(f.name, retry);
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

  return { pending, sheet, failure, act, details, fix, trust, openConfig };
}
