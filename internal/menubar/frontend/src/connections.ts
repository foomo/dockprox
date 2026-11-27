// Maps connections and paths to Overview's rows.
import type {
  ForwardView,
  PathView,
  UpstreamView,
} from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { typeLabels } from "./check";

export type ConnAction = "connect" | "disconnect";

export type ConnRow = {
  name: string;
  description: string;
  state: string;
  alert: boolean;
  ok: boolean;
  action?: { kind: ConnAction; label: string };
};

// shortCauses name a failed connection's cause in a few words.
export const shortCauses: Record<string, string> = {
  pathDown: "Not connected",
  hostKeyUnknown: "Host key not trusted",
  hostKeyChanged: "Host key changed",
  authRefused: "Login refused",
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

export function upstreamRow(u: Upstream, autoconnect: boolean, fromFile: boolean): ConnRow {
  const row: ConnRow = {
    name: u.name,
    description: [typeLabels[u.type] ?? u.type, u.target].filter(Boolean).join(" · "),
    state: "—",
    alert: false,
    ok: false,
  };

  if (fromFile) return row;

  switch (u.state) {
    case "connected":
      return { ...row, state: "Connected", ok: true, action: { kind: "disconnect", label: "Disconnect" } };
    case "connecting":
      return { ...row, state: "Connecting…", action: { kind: "disconnect", label: "Cancel" } };
    case "awaiting approval":
      return { ...row, state: "Waiting for approval…", action: { kind: "disconnect", label: "Cancel" } };
    case "disconnected":
      if (u.failure) {
        return {
          ...row,
          state: shortCauses[u.failure.kind] ?? "Failed",
          alert: true,
          action: { kind: "connect", label: "Try again" },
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
