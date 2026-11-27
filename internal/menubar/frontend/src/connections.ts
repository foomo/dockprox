// Maps connections and paths to Overview's rows.
import type {
  ForwardView,
  HostKeyView,
  PathView,
  ProxyView,
  TunnelView,
  UpstreamView,
} from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { installCommand, secretRef, typeLabels } from "./check";

export type ConnAction = "connect" | "disconnect" | "start" | "stop" | "reviewHostKey" | "fix";

// FixKind is the failure sheet's primary button: a step that fixes the
// cause, or retry, which repeats the row's action.
export type FixKind = "openPrivacy" | "installSudoers" | "copyInstall" | "retry";

// FailureView is what the failure sheet shows for a failed row.
export type FailureView = {
  title: string;
  message: string;
  // steps the user takes, in order; empty when retrying is all there is.
  steps: string[];
  // note is a fallback for when the steps do not help.
  note?: string;
  // detail is the raw error, under Show error.
  detail?: string;
  fix: { kind: FixKind; label: string };
};

export type ConnRow = {
  name: string;
  description: string;
  state: string;
  alert: boolean;
  ok: boolean;
  // failure is set on a failed row; its sheet says why and how to fix it.
  failure?: FailureView;
  action?: { kind: ConnAction; label: string };
  // hostKey is what a reviewHostKey action reviews; changedKey is set for
  // a mismatch.
  hostKey?: HostKeyView;
  changedKey?: boolean;
};

// shortCauses name a failed connection's cause in a few words.
export const shortCauses: Record<string, string> = {
  pathDown: "Not connected",
  hostKeyUnknown: "Host key not trusted",
  hostKeyChanged: "Host key changed",
  authRefused: "Login refused",
  appDataBlocked: "Blocked by macOS",
  secret: "Couldn't read secret",
  agentMissing: "No SSH agent",
  vpnLogin: "Login failed",
  vpnToolMissing: "openconnect not installed",
  tunNeedsSudo: "Needs sudo (tun mode)",
  dns: "Name not found",
  refused: "Refused",
  timeout: "Timed out",
  proxyRefused: "Proxy refused",
  offline: "Offline",
};

type Upstream = Pick<UpstreamView, "name" | "type" | "target" | "state" | "failure">;

// upstreamRow shows a connection. checking is set after a wake from sleep,
// until the states change: a "Connected" may be stale then.
export function upstreamRow(u: Upstream, autoconnect: boolean, fromFile: boolean, checking = false): ConnRow {
  const row: ConnRow = {
    name: u.name,
    description: [typeLabels[u.type] ?? u.type, u.target].filter(Boolean).join(" · "),
    state: "—",
    alert: false,
    ok: false,
  };

  if (fromFile) return row;

  if (checking && u.state !== "connecting" && u.state !== "awaiting approval") {
    const action = u.state === "connected" ? { kind: "disconnect" as const, label: "Disconnect" } : { kind: "connect" as const, label: "Connect" };
    return { ...row, state: "Checking…", action };
  }

  switch (u.state) {
    case "connected":
      return { ...row, state: "Connected", ok: true, action: { kind: "disconnect", label: "Disconnect" } };
    case "connecting":
      return { ...row, state: "Connecting…", action: { kind: "disconnect", label: "Cancel" } };
    case "awaiting approval":
      return { ...row, state: "Waiting for approval…", action: { kind: "disconnect", label: "Cancel" } };
    case "disconnected":
      if (u.failure) {
        const state = shortCauses[u.failure.kind] ?? "Failed";
        if (u.failure.kind === "hostKeyUnknown" || u.failure.kind === "hostKeyChanged") {
          return {
            ...row,
            state,
            alert: true,
            action: { kind: "reviewHostKey", label: "Review host key" },
            hostKey: u.failure.hostKey ?? undefined,
            changedKey: u.failure.kind === "hostKeyChanged" || undefined,
          };
        }
        const failure = failureView(u.name, u.failure);
        const fix = failure.steps.length > 0;
        return { ...row, state, alert: true, failure, action: fix ? { kind: "fix", label: "Fix…" } : { kind: "connect", label: "Try again" } };
      }
      return { ...row, state: "Disconnected", action: { kind: "connect", label: "Connect" } };
    default:
      return { ...row, state: autoconnect ? "Connects when needed" : "Off", action: { kind: "connect", label: "Connect" } };
  }
}

// failureView words a connection's failure for the failure sheet.
export function failureView(name: string, f: { kind: string; detail: string }): FailureView {
  const v: FailureView = {
    title: `Couldn't connect ${name}`,
    message: "",
    steps: [],
    detail: f.detail || undefined,
    fix: { kind: "retry", label: "Try again" },
  };
  const settings = "in the connection's settings";

  switch (f.kind) {
    case "appDataBlocked": {
      const op = f.detail.includes("op://");
      const owner = op || f.detail.includes(".com.1password") ? "1Password" : "another app";
      v.message = `macOS keeps Dockprox from ${owner}'s data${op ? ", so a secret can't be read" : ""}.`;
      v.steps = ["Give Dockprox Full Disk Access.", "Quit and reopen Dockprox."];
      if (op) v.note = "Still failing? Turn on 1Password → Settings → Developer → Integrate with 1Password CLI.";
      v.fix = { kind: "openPrivacy", label: "Open Full Disk Access" };
      break;
    }
    case "secret": {
      const ref = secretRef(f.detail);
      v.message = ref ? `Dockprox couldn't read ${ref}.` : "Dockprox couldn't read a secret.";
      v.steps = ref?.startsWith("op:") ? ["Unlock 1Password.", `Check the reference ${settings}.`] : [`Check the reference ${settings}.`];
      break;
    }
    case "tunNeedsSudo":
      v.message = `${name} runs in tun mode, which needs the sudoers file.`;
      v.steps = ["Install the sudoers file; macOS asks for your administrator password once."];
      v.fix = { kind: "installSudoers", label: "Install…" };
      break;
    case "vpnToolMissing":
      v.message = "openconnect is not installed.";
      v.steps = [`Run ${installCommand} in Terminal.`];
      v.fix = { kind: "copyInstall", label: "Copy command" };
      break;
    case "agentMissing":
      v.message = `No SSH agent answered for ${name}.`;
      v.steps = ["Open 1Password and unlock it.", `Check identityAgent ${settings}.`];
      break;
    case "authRefused":
      v.message = `${name} refused the login.`;
      v.steps = [`Check the user and the key or password ${settings}.`];
      break;
    case "vpnLogin":
      v.message = `${name} login failed.`;
      v.steps = [`Check the user and password ${settings}.`];
      break;
    case "dns":
      v.message = `${name}'s host name could not be resolved.`;
      break;
    case "refused":
      v.message = `${name} refused the connection.`;
      break;
    case "timeout":
      v.message = `${name} did not answer in time.`;
      break;
    case "proxyRefused":
      v.message = `${name} refused the request.`;
      break;
    case "offline":
      v.message = "Your Mac seems to be offline.";
      break;
    default:
      v.message = firstLine(f.detail) || "Connecting failed.";
  }

  return v;
}

// callFailureView words an error a row action returned, such as a start
// or stop that failed outright.
export function callFailureView(name: string, action: ConnAction, err: string): FailureView {
  const verbs: Partial<Record<ConnAction, string>> = { connect: "connect", disconnect: "disconnect", start: "start", stop: "stop" };
  return {
    title: `Couldn't ${verbs[action] ?? "do that for"} ${name}`,
    message: firstLine(err) || "Something went wrong.",
    steps: [],
    detail: err || undefined,
    fix: { kind: "retry", label: "Try again" },
  };
}

// firstLine is an error's first line, trimmed.
function firstLine(s: string): string {
  return (s.split("\n")[0] ?? "").trim();
}

// forwardRow shows a fixed target's probe: answering is undefined until
// the first probe returns.
export function forwardRow(f: Pick<ForwardView, "name" | "addr">, answering: boolean | undefined, fromFile: boolean): ConnRow {
  const row: ConnRow = { name: f.name, description: `${typeLabels.forward} · ${f.addr}`, state: "—", alert: false, ok: false };

  if (fromFile) return row;
  if (answering === undefined) return { ...row, state: "Checking…" };

  return answering ? { ...row, state: "Answering", ok: true } : { ...row, state: "Not answering", alert: true };
}

// proxyRow shows a SOCKS5 or HTTP proxy. It has no state: the proxy is
// dialed per request, with no connection to open or close.
export function proxyRow(p: Pick<ProxyView, "name" | "type" | "addr">): ConnRow {
  const description = [typeLabels[p.type] ?? p.type, p.addr].filter(Boolean).join(" · ");

  return { name: p.name, description, state: "—", alert: false, ok: false };
}

// cap shows at most max rows, failed first, then working, then the rest,
// keeping the order within each.
export function cap(rows: ConnRow[], max = 5): { shown: ConnRow[]; more: number } {
  const rank = (r: ConnRow) => (r.alert ? 0 : r.ok ? 1 : 2);
  const sorted = rows.map((r, i) => ({ r, i })).sort((a, b) => rank(a.r) - rank(b.r) || a.i - b.i);

  return { shown: sorted.slice(0, max).map((x) => x.r), more: Math.max(0, rows.length - max) };
}

export type PathRow = { title: string; hosts: string; count: string; alert: boolean };

// pathRows lists at most max paths in rule order, then Direct last.
export function pathRows(
  paths: Pick<PathView, "upstream" | "type" | "patterns">[],
  failed: Set<string>,
  max = 5,
): { shown: PathRow[]; more: number; direct: PathRow } {
  const rows = paths.map((p) => {
    const n = p.patterns.length;
    const hosts = p.patterns.slice(0, 3).join(", ") + (n > 3 ? ", …" : "");
    return {
      title: p.type === "direct" ? `Direct (${p.upstream})` : `via ${p.upstream}`,
      hosts,
      count: n === 1 ? "1 host" : `${n} hosts`,
      alert: failed.has(p.upstream),
    };
  });

  return {
    shown: rows.slice(0, max),
    more: Math.max(0, rows.length - max),
    direct: { title: "Everything else", hosts: "Direct", count: "", alert: false },
  };
}

// tunnelRow shows a local port: a SOCKS5 or TCP listener.
export function tunnelRow(
  t: Pick<TunnelView, "listen" | "upstream" | "target" | "state" | "error" | "addr" | "held">,
  upstreams: Pick<UpstreamView, "name" | "state">[],
  fromFile: boolean,
): ConnRow {
  const kind = t.target ? `TCP forward to ${t.target}` : "SOCKS5";
  const how = t.upstream ? `through ${t.upstream}` : t.target ? "" : "routes by rules";
  const row: ConnRow = { name: t.listen, description: [kind, how].filter(Boolean).join(" · "), state: "—", alert: false, ok: false };

  if (fromFile) return row;

  if (t.state === "listening") {
    return { ...row, state: `Listening on ${t.addr || t.listen}`, ok: true, action: { kind: "stop", label: "Stop" } };
  }
  if (t.held) return { ...row, state: "Stopped by you", action: { kind: "start", label: "Start" } };
  if (t.error) {
    const inUse = /address already in use/.test(t.error);
    const addr = t.addr || t.listen;
    const failure: FailureView = {
      title: `Couldn't listen on ${addr}`,
      message: inUse ? `${addr} is already in use by another app.` : firstLine(t.error),
      steps: inUse ? ["Quit the app that uses the port, or change the port in this local port's settings."] : [],
      detail: t.error,
      fix: { kind: "retry", label: "Try again" },
    };
    return { ...row, state: inUse ? "Address in use" : "Couldn't listen", alert: true, failure, action: inUse ? { kind: "fix", label: "Fix…" } : { kind: "start", label: "Try again" } };
  }

  const pinned = upstreams.find((u) => u.name === t.upstream);
  if (pinned && pinned.state !== "connected") {
    return { ...row, state: `Waits for ${pinned.name}`, action: { kind: "start", label: `Connect ${pinned.name}` } };
  }

  return { ...row, state: "Stopped", action: { kind: "start", label: "Start" } };
}
