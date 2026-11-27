// Maps Check a host's route, progress and result to what Overview shows.
import type {
  CheckProgress,
  HostKeyView,
  RouteResult,
  TestResult,
  UpstreamView,
} from "../bindings/github.com/foomo/dockprox/internal/menubar/models";

export const typeLabels: Record<string, string> = {
  ssh: "SSH jumphost",
  openconnect: "VPN (OpenConnect)",
  forward: "Fixed target",
  socks5: "SOCKS5 proxy",
  http: "HTTP proxy",
  direct: "Direct",
};

// hopSeconds is the backend's per-hop timeout (HopTimeout).
export const hopSeconds = 15;

// CheckStatus is the part of StatusView a check reads.
export type CheckStatus = {
  state: string;
  autoconnect: boolean;
  configError?: string;
  upstreams: Pick<UpstreamView, "name" | "state">[];
};

export type Route = Pick<RouteResult, "target" | "rule" | "upstreamType" | "via" | "shadowed" | "fromFile" | "configError">;

export type RouteView = {
  title: string;
  detail: string;
  port: string;
  // pathState says whether the path's connections are up.
  pathState?: string;
  // shadowed explains a later rule for another path that never applies.
  shadowed?: { title: string; detail: string };
  // note qualifies the answer.
  note?: string;
  test: { label: string; caption?: string; connect: boolean; disabled?: string };
};

export function hostPort(t: { host: string; port: number }): string {
  return t.host.includes(":") ? `[${t.host}]:${t.port}` : `${t.host}:${t.port}`;
}

const ruleRef = (r: { pattern: string; upstream: string; ruleIndex: number }) =>
  `${r.pattern} → ${r.upstream} (rule ${r.ruleIndex + 1})`;

// downHop returns the first connection on the path that is not connected,
// and its state.
function downHop(r: Route, s: CheckStatus | null): { name: string; state: string } | undefined {
  if (!r.rule || !s || s.state !== "running") return undefined;

  for (const name of [r.via, r.rule.upstream]) {
    const u = name ? s.upstreams.find((x) => x.name === name) : undefined;
    if (u && u.state !== "connected") return { name: u.name, state: u.state ?? "" };
  }

  return undefined;
}

function hopStateText(h: { name: string; state: string }): string {
  switch (h.state) {
    case "connecting":
      return `${h.name} is connecting…`;
    case "awaiting approval":
      return `${h.name} is waiting for approval`;
    default:
      return `${h.name} is not connected`;
  }
}

export function routeView(r: Route, s: CheckStatus | null): RouteView {
  const running = s?.state === "running";
  const v: RouteView = {
    title: "Direct",
    detail: "No route matches; Dockprox connects directly.",
    port: r.target.defaultPort ? `Port ${r.target.port} (default)` : `Port ${r.target.port}`,
    test: { label: "Test connection", connect: false },
  };

  if (r.rule) {
    const type = typeLabels[r.upstreamType ?? ""] ?? r.upstreamType ?? "";
    v.title = r.upstreamType === "direct" ? "Direct" : `via ${r.rule.upstream}`;
    v.detail = [type, `matched by ${r.rule.pattern} (rule ${r.rule.ruleIndex + 1})`, r.via ? `through ${r.via}` : "", r.fromFile ? "from the config file" : ""]
      .filter(Boolean)
      .join(" · ");

    const isConn = s?.upstreams.some((u) => u.name === r.rule?.upstream);
    const down = downHop(r, s);
    if (down) {
      v.pathState = hopStateText(down);
      v.test = s?.autoconnect
        ? { label: `Test (connects ${down.name})`, caption: "May ask for your password or MFA.", connect: true }
        : { label: "Connect and test", caption: "May ask for your password or MFA.", connect: true };
    } else if (isConn && running) {
      v.pathState = `${r.rule.upstream} is connected`;
    }

    const other = (r.shadowed ?? []).find((x) => x.upstream !== r.rule?.upstream);
    if (other) {
      v.shadowed = {
        title: `Your ${other.upstream} route never applies to this host`,
        detail: `${ruleRef(r.rule)} matches first. ${ruleRef(other)} comes later, so it never applies.`,
      };
    }
  }

  if (!running) {
    v.test = { label: "Test connection", connect: false, disabled: "Tests need Dockprox running." };
  } else if (s?.configError) {
    v.note = "Answer from the running config. The file has changes that are not applied.";
  }

  return v;
}

export function progressLabel(p: Pick<CheckProgress, "hop" | "approval"> | null, target: { host: string; port: number }): string {
  if (p?.hop) {
    return p.approval ? `Waiting for approval to connect ${p.hop}…` : `Connecting ${p.hop}…`;
  }

  return `Reaching ${hostPort(target)}…`;
}

export type NextStep =
  | "connectAndTest"
  | "reviewHostKey"
  | "hostKeyDetails"
  | "openConnections"
  | "copyInstall"
  | "checkName"
  | "checkPort"
  | "testAgain"
  | "showLog"
  | "openPrivacy"
  | "connectTools";

export const nextStepLabels: Record<NextStep, string> = {
  connectAndTest: "Connect and test",
  reviewHostKey: "Review host key",
  hostKeyDetails: "Compare keys",
  openConnections: "Open connection settings",
  copyInstall: "Copy install command",
  checkName: "Check the name",
  checkPort: "Check the port",
  testAgain: "Test again",
  showLog: "Show log",
  openPrivacy: "Open Full Disk Access",
  connectTools: "Connect your tools",
};

export const installCommand = "brew install openconnect ocproxy";

// shellQuote quotes s for a shell when it needs it.
function shellQuote(s: string): string {
  return /^[\w@%+=:,./-]+$/.test(s) ? s : `'${s.replaceAll("'", "'\\''")}'`;
}

// knownHostsRemoveCommand returns the command that removes a changed host
// key's old entry from the known_hosts file it came from, or null when
// the expected key is not from known_hosts.
export function knownHostsRemoveCommand(hk: Pick<HostKeyView, "host" | "port" | "source">): string | null {
  if (!hk.source || hk.source === "hostKey") return null;

  const file = hk.source.replace(/:\d+$/, "");
  const host = hk.port && hk.port !== 22 ? `[${hk.host}]:${hk.port}` : hk.host;

  return `ssh-keygen -R ${shellQuote(host)} -f ${shellQuote(file)}`;
}

// secretRef returns the op:// or keychain:// reference an error names.
export function secretRef(raw: string): string | undefined {
  return raw.match(/\b(?:op|keychain):\/\/[^\s:"']+/)?.[0];
}

// appDataBlocked reports an error macOS's app data protection causes: op
// cannot reach the 1Password app, or an agent socket in another app's
// group container is denied. The backend's Classify matches the same.
export function appDataBlocked(raw: string): boolean {
  return (
    (/secret op:\/\//.test(raw) && raw.includes("not currently signed in")) ||
    (/\/Group Containers\//.test(raw) && /permission denied|operation not permitted/.test(raw))
  );
}

// appDataMessage says how to allow Dockprox another app's data: Full Disk
// Access, since macOS does not keep the narrower "data from other apps"
// grant for an ad-hoc signature. op also reports "not signed in" when
// 1Password's CLI integration is off.
export function appDataMessage(raw: string): string {
  const op = raw.includes("op://");
  const owner = op || raw.includes(".com.1password") ? "1Password" : "another app";
  const m = `macOS keeps Dockprox from ${owner}'s data. Give Dockprox Full Disk Access in System Settings → Privacy & Security, then quit and reopen it.`;

  return op ? `${m} If it has access, turn on 1Password → Settings → Developer → Integrate with 1Password CLI.` : m;
}

// secretMessage says which secret could not be read.
export function secretMessage(raw: string): string {
  const ref = secretRef(raw);
  if (!ref) return "Dockprox couldn't read a secret.";

  return `Dockprox couldn't read ${ref}.${ref.startsWith("op:") ? " Is 1Password unlocked?" : ""}`;
}

export type ResultView = {
  tone: "ok" | "fail" | "neutral";
  message: string;
  hint?: string;
  // steps in order; the first is primary.
  steps: NextStep[];
  // detail is the raw error, under Show details.
  detail?: string;
  // hostKeyUpstream is the ssh upstream whose key the sheet reviews.
  hostKeyUpstream?: string;
};

export function resultView(res: TestResult): ResultView {
  const hp = hostPort(res.target);
  const via = res.upstream === "direct" ? "directly" : `via ${res.upstream}`;

  if (res.ok) {
    return {
      tone: "ok",
      message: `Connected to ${hp} ${via} in ${res.ms} ms.`,
      hint: "If your tool still fails, it may not be using Dockprox.",
      steps: ["connectTools"],
    };
  }

  const f = res.failure ?? { kind: "other", detail: "" };
  const hop = f.hop || res.upstream;
  const host = res.target.host;
  const v: ResultView = { tone: "fail", message: "", steps: ["testAgain"], detail: f.detail || undefined };

  switch (f.kind) {
    case "stopped":
      return { tone: "neutral", message: "Dockprox is stopped. Tests need it running.", steps: [] };
    case "cancelled":
      return { tone: "neutral", message: "Not tested: cancelled.", steps: ["testAgain"] };
    case "pathDown":
      v.message = `${hop} is not connected.`;
      v.steps = ["connectAndTest"];
      v.detail = undefined;
      break;
    case "hostKeyUnknown":
      v.message = `${hop}'s host key is not trusted yet.`;
      v.steps = ["reviewHostKey", "testAgain"];
      v.hostKeyUpstream = hop;
      break;
    case "hostKeyChanged":
      v.message = `${hop} presented a different host key than expected.`;
      v.steps = ["hostKeyDetails"];
      v.hostKeyUpstream = hop;
      break;
    case "authRefused":
      v.message = `${hop} refused the login.`;
      v.steps = ["openConnections", "testAgain"];
      break;
    case "appDataBlocked":
      v.message = appDataMessage(f.detail);
      v.steps = ["openPrivacy", "testAgain"];
      break;
    case "secret":
      v.message = secretMessage(f.detail);
      v.steps = ["openConnections", "testAgain"];
      break;
    case "agentMissing":
      v.message = `No SSH agent answered for ${hop}. Is 1Password running?`;
      v.steps = ["openConnections", "testAgain"];
      break;
    case "vpnLogin":
      v.message = `${hop} login failed.`;
      v.steps = ["openConnections", "testAgain"];
      break;
    case "vpnToolMissing":
      v.message = "openconnect is not installed.";
      v.steps = ["copyInstall", "testAgain"];
      break;
    case "tunNeedsSudo":
      v.message = `${hop} needs administrator rights (tun mode). Install the VPN sudoers from the menu bar's Settings.`;
      break;
    case "dns":
      v.message = res.upstream === "direct" ? `${host} could not be resolved.` : `${hop} could not resolve ${host}.`;
      v.steps = ["checkName", "testAgain"];
      break;
    case "refused":
      v.message = `${hp} refused the connection.`;
      v.steps = ["checkPort", "testAgain"];
      break;
    case "timeout":
      v.message = res.hop ? `Timed out connecting ${res.hop} after ${hopSeconds} s.` : `Timed out reaching ${hp} ${via} after ${hopSeconds} s.`;
      v.steps = ["testAgain", "checkPort"];
      break;
    case "proxyRefused":
      v.message = `${hop} refused: ${f.detail.replace(/^.*upstream CONNECT failed: /, "")}.`;
      v.steps = ["openConnections", "testAgain"];
      break;
    case "offline":
      v.message = "Your Mac seems to be offline.";
      break;
    default:
      v.message = `Not reachable: ${(f.detail.split("\n")[0] ?? "").trim() || "unknown error"}.`;
      v.steps = ["testAgain", "showLog"];
  }

  return v;
}
