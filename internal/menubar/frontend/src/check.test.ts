import { describe, expect, test } from "bun:test";
import { type CheckStatus, type Route, progressLabel, resultView, routeView } from "./check";
import { cap, forwardRow, pathRows, upstreamRow } from "./connections";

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
      detail: "No route matches; dockprox connects directly.",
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
    expect(v.test).toEqual({ label: "Test connection", connect: false, disabled: "Tests need dockprox running." });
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
      hint: "If your tool still fails, it may not be using dockprox.",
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
    ["agentMissing", {}, "No SSH agent answered for bastion. Is 1Password running?", ["openConnections", "testAgain"]],
    ["vpnLogin", { hop: "corp-vpn" }, "corp-vpn login failed.", ["openConnections", "testAgain"]],
    ["vpnToolMissing", {}, "openconnect is not installed.", ["copyInstall", "testAgain"]],
    ["dns", {}, "bastion could not resolve myregistry.azurecr.io.", ["checkName", "testAgain"]],
    ["refused", {}, "myregistry.azurecr.io:443 refused the connection.", ["checkPort", "testAgain"]],
    ["timeout", { hop: "bastion" }, "Timed out connecting bastion after 15 s.", ["testAgain", "checkPort"]],
    ["timeout", {}, "Timed out reaching myregistry.azurecr.io:443 via bastion after 15 s.", ["testAgain", "checkPort"]],
    ["proxyRefused", { detail: "upstream CONNECT failed: 407 Proxy Authentication Required" }, "bastion refused: 407 Proxy Authentication Required.", ["openConnections", "testAgain"]],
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
    ["failed", { state: "disconnected", failure: { kind: "hostKeyUnknown", detail: "" } }, false, "Host key not trusted", "Try again", true],
    ["closed", { state: "disconnected" }, false, "Disconnected", "Connect", false],
    ["never connected", { state: "unknown" }, false, "Connects when needed", "Connect", false],
  ])("%s", (_, extra, fromFile, state, action, alert) => {
    const row = upstreamRow({ ...u, ...extra } as never, true, fromFile);
    expect(row.description).toBe("SSH jumphost · jump.example.net");
    expect(row.state).toBe(state);
    expect(row.action?.label).toBe(action as never);
    expect(row.alert).toBe(alert);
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
