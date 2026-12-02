import { describe, expect, test } from "bun:test";
import { type CheckStatus, type Route, knownHostsRemoveCommand, progressLabel, resultView, routeView } from "./check";
import { callFailureView, cap, failureView, forwardRow, pathRows, proxyRow, tunnelRow, upstreamRow } from "./connections";

const target = { host: "myregistry.azurecr.io", port: 443, defaultPort: true };
const viaBastion: Route = {
  target,
  rule: { pattern: "*.azurecr.io", upstream: "bastion", ruleIndex: 0 },
  upstreamType: "ssh",
};
const running = (bastion: string, autoconnect = true, configError = ""): CheckStatus => ({
  state: "running",
  autoconnect,
  configError,
  upstreams: [{ name: "bastion", state: bastion }],
});

describe("routeView", () => {
  test("direct", () => {
    expect(routeView({ target: { host: "docker.io", port: 5000 } }, running("connected"))).toEqual({
      title: "Direct",
      detail: "No route matches; Dockprox connects directly.",
      port: "Port 5000",
      test: { label: "Test connection", connect: false },
    });
  });

  test("via a connected upstream", () => {
    expect(routeView(viaBastion, running("connected"))).toEqual({
      title: "via bastion",
      detail: "SSH jumphost · matched by *.azurecr.io (rule 1)",
      port: "Port 443 (default)",
      pathState: "bastion is connected",
      test: { label: "Test connection", connect: false },
    });
  });

  test.each([
    ["autoconnect on", true, "Test (connects bastion)"],
    ["autoconnect off", false, "Connect and test"],
  ])("path down, %s", (_, auto, label) => {
    const v = routeView(viaBastion, running("unknown", auto));
    expect(v.pathState).toBe("bastion is not connected");
    expect(v.test).toEqual({ label, caption: "May ask for your password or MFA.", connect: true });
  });

  test("the via hop is down first", () => {
    const s: CheckStatus = {
      state: "running",
      autoconnect: true,
      upstreams: [
        { name: "corp-vpn", state: "awaiting approval" },
        { name: "bastion", state: "unknown" },
      ],
    };
    const v = routeView({ ...viaBastion, via: "corp-vpn" }, s);
    expect(v.detail).toBe("SSH jumphost · matched by *.azurecr.io (rule 1) · through corp-vpn");
    expect(v.pathState).toBe("corp-vpn is waiting for approval");
    expect(v.test.label).toBe("Test (connects corp-vpn)");
  });

  test("stopped answers from the file", () => {
    const v = routeView({ ...viaBastion, fromFile: true }, { state: "stopped", autoconnect: true, upstreams: [] });
    expect(v.detail).toBe("SSH jumphost · matched by *.azurecr.io (rule 1) · from the config file");
    expect(v.pathState).toBeUndefined();
    expect(v.test).toEqual({ label: "Test connection", connect: false, disabled: "Tests need Dockprox running." });
  });

  test("unapplied changes qualify the answer", () => {
    expect(routeView(viaBastion, running("connected", true, "line 14")).note).toBe(
      "Answer from the running config. The file has changes that are not applied.",
    );
  });

  test("a shadowed rule for another path", () => {
    const r: Route = {
      target: { host: "git.corp.example.com", port: 443 },
      rule: { pattern: "*.example.com", upstream: "corp-proxy", ruleIndex: 1 },
      upstreamType: "http",
      shadowed: [
        { pattern: "git.corp.example.com", upstream: "corp-proxy", ruleIndex: 2 },
        { pattern: "*.corp.example.com", upstream: "corp-vpn", ruleIndex: 4 },
      ],
    };
    expect(routeView(r, running("connected")).shadowed).toEqual({
      title: "Your corp-vpn route never applies to this host",
      detail: "*.example.com → corp-proxy (rule 2) matches first. *.corp.example.com → corp-vpn (rule 5) comes later, so it never applies.",
    });
  });

  test("a shadowed rule for the same path is not shown", () => {
    const r: Route = { ...viaBastion, shadowed: [{ pattern: "myregistry.azurecr.io", upstream: "bastion", ruleIndex: 3 }] };
    expect(routeView(r, running("connected")).shadowed).toBeUndefined();
  });
});

describe("progressLabel", () => {
  test.each([
    [{ hop: "bastion" }, "Connecting bastion…"],
    [{ hop: "bastion", approval: true }, "Waiting for approval to connect bastion…"],
    [{}, "Reaching myregistry.azurecr.io:443…"],
    [null, "Reaching myregistry.azurecr.io:443…"],
  ])("%j", (p, want) => {
    expect(progressLabel(p, target)).toBe(want);
  });

  test("IPv6", () => {
    expect(progressLabel(null, { host: "::1", port: 8080 })).toBe("Reaching [::1]:8080…");
  });
});

describe("resultView", () => {
  const base = { id: "1", target, upstream: "bastion", ok: false, ms: 0, at: "" };
  const fail = (kind: string, extra: Record<string, unknown> = {}) =>
    resultView({ ...base, failure: { kind, detail: "raw error", ...extra }, ...extra } as never);

  test("reachable", () => {
    expect(resultView({ ...base, ok: true, ms: 120 })).toEqual({
      tone: "ok",
      message: "Connected to myregistry.azurecr.io:443 via bastion in 120 ms.",
      hint: "If your tool still fails, it may not be using Dockprox.",
      steps: ["connectTools"],
    });
    expect(resultView({ ...base, upstream: "direct", ok: true, ms: 9 }).message).toBe(
      "Connected to myregistry.azurecr.io:443 directly in 9 ms.",
    );
  });

  test.each<[string, Record<string, unknown>, string, string[]]>([
    ["cancelled", {}, "Not tested: cancelled.", ["testAgain"]],
    ["pathDown", { hop: "corp-vpn" }, "corp-vpn is not connected.", ["connectAndTest"]],
    ["hostKeyUnknown", {}, "bastion's host key is not trusted yet.", ["reviewHostKey", "testAgain"]],
    ["hostKeyChanged", {}, "bastion presented a different host key than expected.", ["hostKeyDetails"]],
    ["authRefused", {}, "bastion refused the login.", ["openConnections", "testAgain"]],
    [
      "appDataBlocked",
      { detail: "identityAgent: stat /Users/me/Library/Group Containers/2BUA8C4S2C.com.1password/t/agent.sock: operation not permitted", owner: "1Password" },
      "macOS keeps Dockprox from 1Password's data. Give Dockprox Full Disk Access in System Settings → Privacy & Security, then quit and reopen it.",
      ["openPrivacy", "testAgain"],
    ],
    [
      "appDataBlocked",
      { detail: "password: secret op://Employee/x/password: … You are not currently signed in. …", ref: "op://Employee/x/password", owner: "1Password" },
      "macOS keeps Dockprox from 1Password's data. Give Dockprox Full Disk Access in System Settings → Privacy & Security, then quit and reopen it. If it has access, turn on 1Password → Settings → Developer → Integrate with 1Password CLI.",
      ["openPrivacy", "testAgain"],
    ],
    ["secret", { detail: "password: secret op://work/vpn/password: exit status 1", ref: "op://work/vpn/password" }, "Dockprox couldn't read op://work/vpn/password. Is 1Password unlocked?", ["openConnections", "testAgain"]],
    ["agentMissing", {}, "No SSH agent answered for bastion. Is 1Password running?", ["openConnections", "testAgain"]],
    ["vpnLogin", { hop: "corp-vpn" }, "corp-vpn login failed.", ["openConnections", "testAgain"]],
    ["vpnToolMissing", {}, "openconnect is not installed.", ["copyInstall", "testAgain"]],
    ["dns", {}, "bastion could not resolve myregistry.azurecr.io.", ["checkName", "testAgain"]],
    ["refused", {}, "myregistry.azurecr.io:443 refused the connection.", ["checkPort", "testAgain"]],
    ["timeout", { hop: "bastion" }, "Timed out connecting bastion after 15 s.", ["testAgain", "checkPort"]],
    ["timeout", {}, "Timed out reaching myregistry.azurecr.io:443 via bastion after 15 s.", ["testAgain", "checkPort"]],
    ["proxyRefused", { detail: "upstream CONNECT failed: 407 Proxy Authentication Required", status: "407 Proxy Authentication Required" }, "bastion refused: 407 Proxy Authentication Required.", ["openConnections", "testAgain"]],
    ["offline", {}, "Your Mac seems to be offline.", ["testAgain"]],
    ["other", { detail: "boom\nmore" }, "Not reachable: boom.", ["testAgain", "showLog"]],
  ])("%s %j", (kind, extra, message, steps) => {
    const v = fail(kind, extra);
    expect(v.message).toBe(message);
    expect(v.steps).toEqual(steps as never);
  });

  test("host key failures name the upstream to review", () => {
    expect(fail("hostKeyUnknown").hostKeyUpstream).toBe("bastion");
  });

  test("dns on a direct dial", () => {
    expect(resultView({ ...base, upstream: "direct", failure: { kind: "dns", detail: "" } }).message).toBe(
      "myregistry.azurecr.io could not be resolved.",
    );
  });
});

describe("upstreamRow", () => {
  const u = { name: "bastion", type: "ssh", target: "jump.example.net", state: "" };

  test.each<[string, Record<string, unknown>, boolean, string, string | undefined, boolean]>([
    ["from file", {}, true, "—", undefined, false],
    ["connected", { state: "connected" }, false, "Connected", "Disconnect", false],
    ["connecting", { state: "connecting" }, false, "Connecting…", "Cancel", false],
    ["approval", { state: "awaiting approval" }, false, "Waiting for approval…", "Cancel", false],
    ["failed", { state: "disconnected", failure: { kind: "authRefused", detail: "" } }, false, "Login refused", "Fix…", true],
    ["host key", { state: "disconnected", failure: { kind: "hostKeyUnknown", detail: "" } }, false, "Host key not trusted", "Review host key", true],
    ["secret", { state: "disconnected", failure: { kind: "secret", detail: "" } }, false, "Couldn't read secret", "Fix…", true],
    ["app data", { state: "disconnected", failure: { kind: "appDataBlocked", detail: "" } }, false, "Blocked by macOS", "Fix…", true],
    ["timeout", { state: "disconnected", failure: { kind: "timeout", detail: "" } }, false, "Timed out", "Try again", true],
    ["closed", { state: "disconnected" }, false, "Disconnected", "Connect", false],
    ["never connected", { state: "unknown" }, false, "Connects when needed", "Connect", false],
  ])("%s", (_, extra, fromFile, state, action, alert) => {
    const row = upstreamRow({ ...u, ...extra } as never, true, fromFile);
    expect(row.description).toBe("SSH jumphost · jump.example.net");
    expect(row.state).toBe(state);
    expect(row.action?.label).toBe(action as never);
    expect(row.alert).toBe(alert);
  });

  test.each([
    ["connected", "Disconnect"],
    ["disconnected", "Connect"],
  ])("after wake, %s reads Checking…", (state, action) => {
    const row = upstreamRow({ ...u, state }, true, false, true);
    expect(row.state).toBe("Checking…");
    expect(row.action?.label).toBe(action);
    expect(row.alert).toBe(false);
  });

  test("after wake, a dial in flight still shows", () => {
    expect(upstreamRow({ ...u, state: "connecting" }, true, false, true).state).toBe("Connecting…");
  });

  test("a failure macOS causes opens Full Disk Access", () => {
    const detail = "secret op://v/i/f: not currently signed in";
    const row = upstreamRow({ ...u, state: "disconnected", failure: { kind: "appDataBlocked", detail, ref: "op://v/i/f", owner: "1Password" } }, true, false);
    expect(row.failure).toEqual({
      title: "Couldn't connect bastion",
      message: "macOS keeps Dockprox from 1Password's data, so a secret can't be read.",
      steps: ["Give Dockprox Full Disk Access.", "Quit and reopen Dockprox."],
      note: "Still failing? Turn on 1Password → Settings → Developer → Integrate with 1Password CLI.",
      detail,
      fix: { kind: "openPrivacy", label: "Open Full Disk Access" },
    });
  });

  test("a host key failure has no failure sheet", () => {
    expect(upstreamRow({ ...u, state: "disconnected", failure: { kind: "hostKeyUnknown", detail: "" } }, true, false).failure).toBeUndefined();
  });

  test("off without autoconnect", () => {
    expect(upstreamRow({ ...u, state: "unknown" }, false, false).state).toBe("Off");
  });
});

describe("forwardRow", () => {
  const f = { name: "staging", addr: "127.0.0.1:8443" };
  test.each<[boolean | undefined, boolean, string]>([
    [undefined, false, "Checking…"],
    [true, false, "Answering"],
    [false, false, "Not answering"],
    [true, true, "—"],
  ])("%p fromFile=%p", (answering, fromFile, state) => {
    expect(forwardRow(f, answering, fromFile).state).toBe(state);
  });
});

describe("proxyRow", () => {
  test("type and address, no state or action", () => {
    expect(proxyRow({ name: "corp", type: "http", addr: "proxy.corp:3128" })).toEqual({
      name: "corp",
      description: "HTTP proxy · proxy.corp:3128",
      state: "—",
      alert: false,
      ok: false,
    });
    expect(proxyRow({ name: "sock", type: "socks5" }).description).toBe("SOCKS5 proxy");
  });
});

describe("cap", () => {
  test("failed first, then working, at most max", () => {
    const row = (name: string, alert = false, ok = false) => ({ name, description: "", state: "", alert, ok });
    const got = cap([row("a"), row("b", false, true), row("c", true), row("d"), row("e", true)], 3);
    expect(got.shown.map((r) => r.name)).toEqual(["c", "e", "b"]);
    expect(got.more).toBe(2);
  });
});

describe("pathRows", () => {
  test("rule order, capped, Direct last", () => {
    const paths = [
      { upstream: "bastion", type: "ssh", patterns: ["*.azurecr.io", "ghcr.io"] },
      { upstream: "corp-proxy", type: "http", patterns: ["a", "b", "c", "d"] },
      { upstream: "lan", type: "direct", patterns: ["x"] },
    ];
    const got = pathRows(paths, new Set(["bastion"]), 2);
    expect(got.shown).toEqual([
      { title: "via bastion", hosts: "*.azurecr.io, ghcr.io", count: "2 hosts", alert: true },
      { title: "via corp-proxy", hosts: "a, b, c, …", count: "4 hosts", alert: false },
    ]);
    expect(got.more).toBe(1);
    expect(got.direct.title).toBe("Everything else");
  });
});

describe("tunnelRow", () => {
  const ups = [{ name: "bastion", state: "unknown" }];
  const t = { listen: "127.0.0.1:1080", state: "stopped" };

  test.each<[string, Record<string, unknown>, boolean, string, string | undefined, boolean]>([
    ["from file", {}, true, "—", undefined, false],
    ["listening", { state: "listening", addr: "127.0.0.1:1080" }, false, "Listening on 127.0.0.1:1080", "Stop", false],
    ["held", { held: true, upstream: "bastion" }, false, "Stopped by you", "Start", false],
    ["in use", { error: "listen tcp 127.0.0.1:1080: bind: address already in use", failure: { kind: "addrInUse", detail: "", addr: "127.0.0.1:1080" } }, false, "Address in use", "Fix…", true],
    ["other bind error", { error: "permission denied" }, false, "Couldn't listen", "Try again", true],
    ["waits", { upstream: "bastion" }, false, "Waits for bastion", "Connect bastion", false],
    ["stopped", {}, false, "Stopped", "Start", false],
  ])("%s", (_, extra, fromFile, state, action, alert) => {
    const row = tunnelRow({ ...t, ...extra } as never, ups, fromFile);
    expect(row.state).toBe(state);
    expect(row.action?.label).toBe(action as never);
    expect(row.alert).toBe(alert);
  });

  test("descriptions", () => {
    expect(tunnelRow(t, ups, true).description).toBe("SOCKS5 · routes by rules");
    expect(tunnelRow({ ...t, upstream: "bastion" }, ups, true).description).toBe("SOCKS5 · through bastion");
    expect(tunnelRow({ ...t, target: "db:5432" }, ups, true).description).toBe("TCP forward to db:5432");
  });
});

describe("knownHostsRemoveCommand", () => {
  test.each<[Record<string, unknown>, string | null]>([
    [{ host: "jump.example.net", port: 22, source: "/Users/me/.ssh/known_hosts:42" }, "ssh-keygen -R jump.example.net -f /Users/me/.ssh/known_hosts"],
    [{ host: "jump.example.net", port: 2222, source: "/Users/me/.ssh/known_hosts:7" }, "ssh-keygen -R '[jump.example.net]:2222' -f /Users/me/.ssh/known_hosts"],
    [{ host: "10.0.0.1", port: 22, source: "/Users/Jo Doe/.ssh/known_hosts:1" }, "ssh-keygen -R 10.0.0.1 -f '/Users/Jo Doe/.ssh/known_hosts'"],
    [{ host: "jump.example.net", port: 22, source: "hostKey" }, null],
    [{ host: "jump.example.net", port: 22 }, null],
  ])("%j", (hk, want) => {
    expect(knownHostsRemoveCommand(hk as never)).toBe(want);
  });
});

describe("failureView", () => {
  test.each<[string, string, string, number, string]>([
    ["secret", "op://work/vpn/password", "Dockprox couldn't read op://work/vpn/password.", 2, "retry"],
    ["tunNeedsSudo", "", "vpn runs in tun mode, which needs the sudoers file.", 1, "installSudoers"],
    ["vpnToolMissing", "", "openconnect is not installed.", 1, "copyInstall"],
    ["timeout", "dial: i/o timeout", "vpn did not answer in time.", 0, "retry"],
    ["other", "boom\nmore", "boom", 0, "retry"],
  ])("%s", (kind, detail, message, steps, fix) => {
    const v = failureView("vpn", kind === "secret" ? { kind, detail: "", ref: detail } : { kind, detail });
    expect(v.title).toBe("Couldn't connect vpn");
    expect(v.message).toBe(message);
    expect(v.steps).toHaveLength(steps);
    expect(v.fix.kind).toBe(fix as never);
  });

  test("a failed call names the action", () => {
    expect(callFailureView("db", "start", "listen: denied\nstack").title).toBe("Couldn't start db");
    expect(callFailureView("db", "start", "listen: denied\nstack").message).toBe("listen: denied");
  });
});
