// Maps connections and paths to Overview's rows.
import type {
  ForwardView,
  HostKeyView,
  PathView,
  ProxyView,
  TunnelView,
  UpstreamView,
} from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { appDataMessage, typeLabels } from "./check";

export type ConnAction = "connect" | "disconnect" | "start" | "stop" | "reviewHostKey";

export type ConnRow = {
  name: string;
  description: string;
  state: string;
  alert: boolean;
  ok: boolean;
  // hint says how to fix a failure the row cannot fix itself.
  hint?: string;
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
        const hostKey = u.failure.kind === "hostKeyUnknown" || u.failure.kind === "hostKeyChanged";
        return {
          ...row,
          state: shortCauses[u.failure.kind] ?? "Failed",
          alert: true,
          action: hostKey ? { kind: "reviewHostKey", label: "Review host key" } : { kind: "connect", label: "Try again" },
          hostKey: hostKey ? (u.failure.hostKey ?? undefined) : undefined,
          changedKey: u.failure.kind === "hostKeyChanged" || undefined,
          hint: u.failure.kind === "appDataBlocked" ? appDataMessage(u.failure.detail) : undefined,
        };
      }
      return { ...row, state: "Disconnected", action: { kind: "connect", label: "Connect" } };
    default:
      return { ...row, state: autoconnect ? "Connects when needed" : "Off", action: { kind: "connect", label: "Connect" } };
  }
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
    return { ...row, state: inUse ? "Address in use" : "Couldn't listen", alert: true, action: { kind: "start", label: "Try again" } };
  }

  const pinned = upstreams.find((u) => u.name === t.upstream);
  if (pinned && pinned.state !== "connected") {
    return { ...row, state: `Waits for ${pinned.name}`, action: { kind: "start", label: `Connect ${pinned.name}` } };
  }

  return { ...row, state: "Stopped", action: { kind: "start", label: "Start" } };
}
