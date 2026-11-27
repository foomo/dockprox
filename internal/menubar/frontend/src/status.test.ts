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
      { title: "dockprox is running", detail: `Listening on ${listen} · Config applied T(2026-11-27T14:02:00Z)`, actions: ["stop"], drift: undefined },
    ],
    [
      "running, never applied, drift",
      { state: "running", listenAddr: listen, configError: "line 14: unknown upstream" },
      { title: "dockprox is running", detail: `Listening on ${listen}`, actions: ["stop"], drift: "line 14: unknown upstream" },
    ],
    ["starting", { state: "starting" }, { title: "Starting dockprox…", detail: "", actions: ["stop"], disabled: "Starting" }],
    [
      "stopped",
      { state: "stopped", listenAddr: listen },
      { title: "dockprox is stopped", detail: `Traffic sent to ${listen} fails until you start it.`, actions: ["start"] },
    ],
    [
      "stopped, file unreadable",
      { state: "stopped" },
      { title: "dockprox is stopped", detail: "Traffic sent to dockprox fails until you start it.", actions: ["start"] },
    ],
    [
      "port in use",
      { state: "error", listenAddr: listen, lastError: portInUse },
      {
        title: "dockprox couldn't start",
        detail: `${listen} is already in use by another app.`,
        raw: portInUse,
        actions: ["changePort", "start", "showLog"],
      },
    ],
    [
      "local port in use",
      {
        state: "error",
        listenAddr: listen,
        lastError: 'listener "127.0.0.1:1080": listen: listen tcp 127.0.0.1:1080: bind: address already in use',
      },
      {
        title: "dockprox couldn't start",
        detail: "Local port 127.0.0.1:1080 is already in use by another app.",
        raw: 'listener "127.0.0.1:1080": listen: listen tcp 127.0.0.1:1080: bind: address already in use',
        actions: ["changeLocalPort", "start", "showLog"],
      },
    ],
    [
      "openconnect missing",
      { state: "error", lastError: "openconnect not found in $PATH or [/opt/homebrew/bin] (brew install openconnect ocproxy)" },
      {
        title: "dockprox couldn't start",
        detail: "openconnect is not installed. Install it with: brew install openconnect ocproxy",
        raw: "openconnect not found in $PATH or [/opt/homebrew/bin] (brew install openconnect ocproxy)",
        actions: ["start", "showLog"],
      },
    ],
    [
      "tun needs sudoers",
      { state: "error", lastError: 'upstream "vpn": tun mode needs passwordless sudo for openconnect, kill and route: run "dockprox tun install"' },
      {
        title: "dockprox couldn't start",
        detail: "A VPN in tun mode needs the sudoers file, so openconnect can run with sudo.",
        raw: 'upstream "vpn": tun mode needs passwordless sudo for openconnect, kill and route: run "dockprox tun install"',
        actions: ["installSudoers", "showLog"],
      },
    ],
    [
      "config error",
      { state: "error", lastError: "load config: upstreams.vpn: server: required" },
      {
        title: "dockprox couldn't start",
        detail: "The config file has an error.",
        raw: "load config: upstreams.vpn: server: required",
        actions: ["start", "showLog"],
      },
    ],
    [
      "1Password secret",
      { state: "error", lastError: 'upstream "vpn": secret op://work/vpn/password: exit status 1' },
      {
        title: "dockprox couldn't start",
        detail: "dockprox couldn't read op://work/vpn/password. Is 1Password unlocked?",
        raw: 'upstream "vpn": secret op://work/vpn/password: exit status 1',
        actions: ["start", "showLog"],
      },
    ],
    [
      "1Password app unreachable",
      { state: "error", lastError: "upstream \"vpn\": password: secret op://work/vpn/password: could not read secret 'op://work/vpn/password': error initializing client: You are not currently signed in. Please run `op signin --help` for instructions: exit status 1" },
      {
        title: "dockprox couldn't start",
        detail:
          "macOS keeps Dockprox from 1Password's data. Allow it in System Settings → Privacy & Security → Dockprox. If it is allowed, turn on 1Password → Settings → Developer → Integrate with 1Password CLI.",
        raw: "upstream \"vpn\": password: secret op://work/vpn/password: could not read secret 'op://work/vpn/password': error initializing client: You are not currently signed in. Please run `op signin --help` for instructions: exit status 1",
        actions: ["openPrivacy", "start", "showLog"],
      },
    ],
    [
      "keychain secret",
      { state: "error", lastError: "secret keychain://vpn/me: not found" },
      {
        title: "dockprox couldn't start",
        detail: "dockprox couldn't read keychain://vpn/me.",
        raw: "secret keychain://vpn/me: not found",
        actions: ["start", "showLog"],
      },
    ],
    [
      "other",
      { state: "error", lastError: "boom\nmore" },
      { title: "dockprox couldn't start", detail: "boom", raw: undefined, actions: ["start", "showLog"] },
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
