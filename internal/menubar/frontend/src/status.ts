// Maps the controller status to what the sidebar card and the Overview
// status row show. Components only render the result.
import type { StatusView } from "../bindings/github.com/foomo/dockprox/internal/menubar/models";
import { appDataBlocked, appDataMessage, secretMessage, secretRef } from "./check";

export type Section = "overview" | "routes" | "connections" | "ports" | "settings";

export const sections: { id: Section; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "routes", label: "Routes" },
  { id: "connections", label: "Connections" },
  { id: "ports", label: "Local ports" },
  { id: "settings", label: "Settings" },
];

// Status is the part of StatusView the mapping reads.
export type Status = Pick<StatusView, "state" | "listenAddr" | "lastError" | "configError" | "appliedAt">;

export type Card = {
  title: string;
  // alert adds the alert glyph: a failed start or unapplied changes.
  alert: boolean;
};

export function card(s: Status | null): Card {
  switch (s?.state) {
    case "running":
      return { title: s.listenAddr ? `Running · ${s.listenAddr}` : "Running", alert: !!s.configError };
    case "starting":
      return { title: "Starting…", alert: false };
    case "stopped":
      return { title: "Stopped", alert: false };
    case "error":
      return { title: "Couldn't start", alert: true };
    default:
      return { title: "", alert: false };
  }
}

export type Action = "start" | "stop" | "changePort" | "changeLocalPort" | "installSudoers" | "openPrivacy" | "showLog";

export type Row = {
  title: string;
  detail: string;
  // raw is the error text under the plain one, so it can be searched.
  raw?: string;
  // actions in order; the first is primary.
  actions: Action[];
  // disabled names the reason the actions are disabled.
  disabled?: string;
  // drift is the second row: the file has changes that are not applied.
  drift?: string;
};

// formatTime renders an RFC 3339 time as the user's local hour and minute.
export function formatTime(iso: string): string {
  return new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" }).format(new Date(iso));
}

export function statusRow(s: Status | null, time: (iso: string) => string = formatTime): Row | null {
  switch (s?.state) {
    case "running": {
      const parts = [s.listenAddr ? `Listening on ${s.listenAddr}` : "", s.appliedAt ? `Config applied ${time(s.appliedAt)}` : ""];
      return {
        title: "dockprox is running",
        detail: parts.filter(Boolean).join(" · "),
        actions: ["stop"],
        drift: s.configError || undefined,
      };
    }
    case "starting":
      return { title: "Starting dockprox…", detail: "", actions: ["stop"], disabled: "Starting" };
    case "stopped":
      return {
        title: "dockprox is stopped",
        detail: s.listenAddr ? `Traffic sent to ${s.listenAddr} fails until you start it.` : "Traffic sent to dockprox fails until you start it.",
        actions: ["start"],
      };
    case "error":
      return startError(s.lastError ?? "", s.listenAddr ?? "");
    default:
      return null;
  }
}

// startError explains why Start failed and offers the fix first.
function startError(raw: string, listen: string): Row {
  const row: Row = { title: "dockprox couldn't start", detail: "", raw: raw || undefined, actions: ["start", "showLog"] };

  const listener = raw.match(/listener "([^"]+)"/);

  if (raw.includes("brew install openconnect")) {
    row.detail = "openconnect is not installed. Install it with: brew install openconnect ocproxy";
  } else if (raw.includes("tun mode needs passwordless sudo")) {
    row.detail = "A VPN in tun mode needs the sudoers file, so openconnect can run with sudo.";
    row.actions = ["installSudoers", "showLog"];
  } else if (/address already in use/.test(raw) && listener) {
    row.detail = `Local port ${listener[1]} is already in use by another app.`;
    row.actions = ["changeLocalPort", "start", "showLog"];
  } else if (/address already in use/.test(raw)) {
    const addr = raw.match(/listen tcp (\S+): bind/)?.[1] ?? listen;
    row.detail = addr ? `${addr} is already in use by another app.` : "The listen address is already in use by another app.";
    row.actions = ["changePort", "start", "showLog"];
  } else if (appDataBlocked(raw)) {
    row.detail = appDataMessage(raw);
    row.actions = ["openPrivacy", "start", "showLog"];
  } else if (secretRef(raw)) {
    row.detail = secretMessage(raw);
  } else if (raw.startsWith("load config")) {
    row.detail = "The config file has an error.";
  } else {
    row.detail = raw.split("\n")[0] || "An unknown error stopped it.";
    row.raw = undefined;
  }

  return row;
}

export const actionLabels: Record<Action, string> = {
  start: "Start",
  stop: "Stop",
  changePort: "Change the port",
  changeLocalPort: "Change the local port",
  installSudoers: "Install sudoers file…",
  openPrivacy: "Open Privacy & Security",
  showLog: "Show log",
};

// actionLabel names an action; a failed start retries with "Try again".
export function actionLabel(s: Status | null, a: Action): string {
  return a === "start" && s?.state === "error" ? "Try again" : actionLabels[a];
}
