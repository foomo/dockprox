import { describe, expect, test } from "bun:test";
import { type Status, actionLabel, card, statusRow } from "./status";

const time = (iso: string) => `T(${iso})`;
const listen = "127.0.0.1:8888";
const portInUse = "listen tcp 127.0.0.1:8888: bind: address already in use";

describe("card", () => {
  test.each<[string, Status | null, ReturnType<typeof card>]>([
    ["loading", null, { title: "", alert: false }],
    ["running", { state: "running", listenAddr: listen }, { title: `Running · ${listen}`, alert: false }],
    ["running, drift", { state: "running", listenAddr: listen, configError: "line 14" }, { title: `Running · ${listen}`, alert: true }],
    ["starting", { state: "starting" }, { title: "Starting…", alert: false }],
    ["stopped", { state: "stopped", listenAddr: listen }, { title: "Stopped", alert: false }],
    ["error", { state: "error", lastError: portInUse }, { title: "Couldn't start", alert: true }],
  ])("%s", (_, s, want) => {
    expect(card(s)).toEqual(want);
  });
});

describe("statusRow", () => {
  test.each<[string, Status | null, ReturnType<typeof statusRow>]>([
    ["loading", null, null],
    [
      "running",
      { state: "running", listenAddr: listen, appliedAt: "2026-11-27T14:02:00Z" },
      { title: "Dockprox is running", detail: `Listening on ${listen} · Config applied T(2026-11-27T14:02:00Z)`, actions: ["stop"], drift: undefined },
    ],
    [
      "running, never applied, drift",
      { state: "running", listenAddr: listen, configError: "line 14: unknown upstream" },
      { title: "Dockprox is running", detail: `Listening on ${listen}`, actions: ["stop"], drift: "line 14: unknown upstream" },
    ],
    ["starting", { state: "starting" }, { title: "Starting Dockprox…", detail: "", actions: ["stop"], disabled: "Starting" }],
    [
      "stopped",
      { state: "stopped", listenAddr: listen },
      { title: "Dockprox is stopped", detail: `Traffic sent to ${listen} fails until you start it.`, actions: ["start"] },
    ],
    [
      "stopped, file unreadable",
      { state: "stopped" },
      { title: "Dockprox is stopped", detail: "Traffic sent to Dockprox fails until you start it.", actions: ["start"] },
    ],
    [
      "port in use",
      { state: "error", listenAddr: listen, lastError: portInUse, lastFailure: { kind: "addrInUse", detail: portInUse, addr: listen } },
      {
        title: "Dockprox couldn't start",
        detail: `${listen} is already in use by another app.`,
        raw: portInUse,
        actions: ["changePort", "start", "showLog"],
      },
    ],
    [
      "openconnect missing",
      { state: "error", lastFailure: { kind: "vpnToolMissing", detail: "openconnect not found in $PATH or [/opt/homebrew/bin] (brew install openconnect ocproxy)" } },
      {
        title: "Dockprox couldn't start",
        detail: "openconnect is not installed. Install it with: brew install openconnect ocproxy",
        raw: "openconnect not found in $PATH or [/opt/homebrew/bin] (brew install openconnect ocproxy)",
        actions: ["start", "showLog"],
      },
    ],
    [
      "tun needs sudoers",
      { state: "error", lastFailure: { kind: "tunNeedsSudo", detail: 'upstream "vpn": tun mode needs passwordless sudo for openconnect, kill and route: run "dockprox tun install"' } },
      {
        title: "Dockprox couldn't start",
        detail: "A VPN in tun mode needs the sudoers file, so openconnect can run with sudo.",
        raw: 'upstream "vpn": tun mode needs passwordless sudo for openconnect, kill and route: run "dockprox tun install"',
        actions: ["installSudoers", "showLog"],
      },
    ],
    [
      "config error",
      { state: "error", lastFailure: { kind: "config", detail: "load config: upstreams.vpn: server: required" } },
      {
        title: "Dockprox couldn't start",
        detail: "The config file has an error.",
        raw: "load config: upstreams.vpn: server: required",
        actions: ["start", "showLog"],
      },
    ],
    [
      "1Password secret",
      { state: "error", lastFailure: { kind: "secret", detail: 'upstream "vpn": secret op://work/vpn/password: exit status 1', ref: "op://work/vpn/password" } },
      {
        title: "Dockprox couldn't start",
        detail: "Dockprox couldn't read op://work/vpn/password. Is 1Password unlocked?",
        raw: 'upstream "vpn": secret op://work/vpn/password: exit status 1',
        actions: ["start", "showLog"],
      },
    ],
    [
      "1Password app unreachable",
      {
        state: "error",
        lastFailure: {
          kind: "appDataBlocked",
          detail: "upstream \"vpn\": password: secret op://work/vpn/password: could not read secret 'op://work/vpn/password': error initializing client: You are not currently signed in. Please run `op signin --help` for instructions: exit status 1",
          ref: "op://work/vpn/password",
          owner: "1Password",
        },
      },
      {
        title: "Dockprox couldn't start",
        detail:
          "macOS keeps Dockprox from 1Password's data. Give Dockprox Full Disk Access in System Settings → Privacy & Security, then quit and reopen it. If it has access, turn on 1Password → Settings → Developer → Integrate with 1Password CLI.",
        raw: "upstream \"vpn\": password: secret op://work/vpn/password: could not read secret 'op://work/vpn/password': error initializing client: You are not currently signed in. Please run `op signin --help` for instructions: exit status 1",
        actions: ["openPrivacy", "start", "showLog"],
      },
    ],
    [
      "keychain secret",
      { state: "error", lastFailure: { kind: "secret", detail: "secret keychain://vpn/me: not found", ref: "keychain://vpn/me" } },
      {
        title: "Dockprox couldn't start",
        detail: "Dockprox couldn't read keychain://vpn/me.",
        raw: "secret keychain://vpn/me: not found",
        actions: ["start", "showLog"],
      },
    ],
    [
      "other",
      { state: "error", lastError: "boom\nmore" },
      { title: "Dockprox couldn't start", detail: "boom", raw: undefined, actions: ["start", "showLog"] },
    ],
  ])("%s", (_, s, want) => {
    expect(statusRow(s, time)).toEqual(want);
  });
});

describe("actionLabel", () => {
  test("a failed start retries", () => {
    expect(actionLabel({ state: "error" }, "start")).toBe("Try again");
    expect(actionLabel({ state: "stopped" }, "start")).toBe("Start");
    expect(actionLabel({ state: "running" }, "stop")).toBe("Stop");
  });
});
