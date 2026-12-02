# Menu bar app (macOS)

A native menu bar app ships as a separate `dockprox-menubar` binary. It runs a `dockprox` proxy in-process and
applies changes to its config file as you save them. The menu bar menu shows the status and opens and closes
connections; everything else lives in the Dockprox window.

::: info Platform The menu bar app is **macOS only** (Wails-backed, requires cgo + macOS SDK). It is not part of the
standard `dockprox` release archives — build it locally on a Mac.
:::

## Install

```sh
brew install --cask foomo/tap/dockprox-menubar
```

::: warning Unsigned app The app is currently ad-hoc signed, not notarized. On first launch, macOS Gatekeeper will block
it — open **System Settings → Privacy & Security** and click **Open Anyway**, then confirm in the dialog that appears.
:::

## Build & run

From this repo on macOS:

```sh
make build.menubar
bin/dockprox-menubar
```

Or run from source:

```sh
go run -tags=safe ./cmd/dockprox-menubar
```

The proxy auto-starts when the app launches. The menu bar icon shows the running or stopped state and blinks while a
connection is being opened. On the very first launch, when the app has just written a default config, the window opens
on Map; on every other launch the app stays in the menu bar.

## Flags

```sh
dockprox-menubar [--config PATH]
```

| Flag       | Description                                          |
|------------|------------------------------------------------------|
| `--config` | YAML config file. Default: auto-resolve (see below). |

## Config resolution

When `--config` is omitted, the app searches in this order:

1. `$XDG_CONFIG_HOME/dockprox/config.yaml` (if `XDG_CONFIG_HOME` is set)
2. `~/.config/dockprox/config.yaml` (when `XDG_CONFIG_HOME` is unset)
3. `~/.dockprox.yaml`

If none of these exist, a default config is written:

- to `$XDG_CONFIG_HOME/dockprox/config.yaml` when `XDG_CONFIG_HOME` is set,
- otherwise to `~/.dockprox.yaml`.

Parent directories are created as needed.

## Logging

The menu bar app always logs to the OS cache dir, `~/Library/Caches/org.foomo.dockprox/dockprox.log`; it ignores
`logFile` from the config.

## Menu

| Item | Effect |
|------|--------|
| **Version** | `🏄‍♂️ v1.x.y`. Opens the [releases page](https://github.com/foomo/dockprox/releases). |
| **Status** | `Status: Running · 127.0.0.1:8888`, `Status: Stopped`, `Status: Starting…` or `Status: ⚠︎ Couldn't start`; `· ⚠︎ changes not applied` while the running config differs from the file. Greyed out; the window has the details. |
| **Open Dockprox…** | Opens the window. |
| *(connection rows)* | While running: one row per `ssh` and `openconnect` upstream, e.g. `◉ bastion (ssh)`; the glyph shows the state: `◉` connected, `⊙` connecting, `☎︎` waiting for an approval, `⚠︎` failed, `○` disconnected. Click a disconnected one (`○`, `⚠︎`) to connect it, or a connected or connecting one to disconnect it — see [Upstream connection](#upstream-connection). |
| **Check a host…** | Opens the window on Map with the Check a host field focused. |
| **Launch Chrome** | Opens the [isolated Chrome](#isolated-chrome). Only while running. |
| **↺ Restart** | Stops and starts the proxy, rebuilding every connection and listener from the config file. Only while running. |
| **⏏︎ Quit Dockprox** | Stops the proxy and exits the app. |

```
┌──────────────────────────────────────┐
│ 🏄‍♂️ v1.x.y                            │
│ Status: Running · 127.0.0.1:8888     │
│ Open Dockprox…                       │
├──────────────────────────────────────┤
│ ◉ bastion (ssh)                      │
│ ○ vpn (openconnect)                  │
├──────────────────────────────────────┤
│ Check a host…                        │
│ Launch Chrome                        │
├──────────────────────────────────────┤
│ ↺ Restart                            │
│ ⏏︎ Quit Dockprox                      │
└──────────────────────────────────────┘
```

Notifications say what the menu shows only as a glyph or not at all:

- a VPN that waits for you to approve the login on your device, or an SSH key request waiting in 1Password (always);
- Dockprox failing to start, with why (e.g. the port is in use), a config file change that is not applied, and a local
  port that cannot listen (always, except right after a menu action whose dialog says it);
- a connection that came up, dropped or failed, and a config file edited outside the app and applied (only while the
  window is closed).

Clicking one opens the window on what it is about: Connections, Local ports or Overview.
Notifications need `Dockprox.app` (macOS asks to allow them on the first start); run as a bare binary, there are none.

When a menu action fails (connect, disconnect, Restart, Launch Chrome), a dialog says why, with **Open Dockprox** and,
when macOS blocks 1Password's data, **Open Full Disk Access**. Cancelling or disconnecting shows none.

## Window

The window has a sidebar with the status, seven sections and, at the bottom, the version and a cog that opens Settings. **Start** / **Stop** sits at the top right on every section. Closing it keeps the app running in the menu bar.

| Section | What it does |
|---------|--------------|
| **Map** | Where traffic goes as a graph filling the window: from your tools through Dockprox, each route (a stack of its hosts) and each hop (outermost `via` first; a connection several routes share is one node) to where the traffic ends. Direct traffic ends in the internet, a fixed target at its address, a local port at its target, and everything else in the network behind its last hop (the jumphost's, the VPN's or the proxy's). Edges take the state color of the hop they lead into, connected ones carry moving packets, and failed ones show a break. Drag or scroll to pan, pinch or ⌘-scroll to zoom (or − / + / **Fit**); click a node to trace its paths and open a card with its details and actions (connect, disconnect, Fix…, Edit…). **Check a host** floats over the map: it says which route a host takes as you type and traces that route, and **Test connection** dials it through the same path the proxy uses, with a plain reason and next step when it fails (an untrusted host key can be reviewed and pinned from there). |
| **Overview** | The status, and why a start failed with the fix (change the port, install the sudoers file). Below: the connections and where traffic goes as a list. |
| **Routes** | Add a route at the top; routes grouped by path, collapsed until opened. A host that an earlier rule always matches first is marked "Never applies". **Order** lists the rules in file order to move them; the first match wins. |
| **Connections** | Each upstream with its live state, connect / disconnect, and the host-key review; open one to edit it. A failed one shows its cause; click it, or **Fix…**, for a sheet with the reason, the steps, the fix and the raw error (**Show error**, **Copy error**). **Add connection** adds a new one on top. |
| **Local ports** | Each SOCKS5 or TCP listener with its state and start / stop; open one to edit it. A listener whose address is taken shows **Address in use** with **Try again**; the proxy and the other listeners run. |
| **Chrome** | **Launch Chrome** opens the [isolated Chrome](#isolated-chrome); below, the `chrome` section's fields. |
| **Logs** | The live log with the log level, **Follow** and **Show in Finder**. |
| **Settings** | Appearance (System / Light / Dark), **Connect automatically** (autoconnect), **Start at login**, Full Disk Access, the config file (show in Finder, open in editor), the general fields and the tun-mode sudoers file (install, show in Finder). |

Edits on Routes, Connections, Local ports, Chrome, Logs (the level) and Settings form one draft; **Save…** writes it to the config file,
keeping its comments and layout, and lists the sessions the change would cut before it does.

Appearance, autoconnect and start at login are app preferences: they are saved in
`~/Library/Application Support/dockprox/settings.json`, not in the config file.

## Config changes

Edit the resolved config file with any editor. The app watches it (and the target of a symlinked config) and applies
each save once the file has been quiet for 300 ms. Only what changed is rebuilt, so ssh and VPN sessions that the change
does not touch stay up and ask for no new approval:

| Change                                   | Effect                                                                                                                                                                         |
|------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| Rule added, edited, removed or reordered | The next request uses the new rules. Open connections keep their route.                                                                                                        |
| Upstream changed                         | That upstream is rebuilt, and so are `ssh` upstreams that use it as `via`. Their sessions are cut; listeners pinned to them are rebound. A cut session reconnects on the next request that needs it (with Autoconnect off, on a click). |
| Upstream added                           | Built; it connects when a request needs it, as at start.                                                                                                                       |
| Upstream removed or renamed              | The old one is closed and its sessions cut; a renamed one is built under its new name.                                                                                          |
| Listener added, removed or changed       | Only that listener is bound, closed or rebound. Connections it already accepted keep working.                                                                                  |
| Main `listen` changed                    | The proxy moves to the new address; accepted connections keep working. Point clients at the new address.                                                                       |
| `logLevel` changed                       | Applies at once.                                                                                                                                                                |
| `logFile` changed                        | Ignored by the menu bar app — see [Logging](#logging).                                                                                                                          |
| `chrome` changed                         | Used at the next **Launch Chrome**.                                                                                                                                             |

After a save from the window, a banner shows what was applied, such as `Applied: rules changed, upstream vpn replaced`.

A file that does not load (a YAML or validation error) or that was deleted changes nothing: the proxy keeps running the
last good config, Overview shows "Changes in the file are not applied" with the error, and the menu's status line says
`changes not applied`, until a valid save. The same happens when part of a change failed, such as a listener whose
address is taken.

While the proxy is stopped, saves are not applied; **Start** reads the file. To rebuild everything from scratch, use
**Restart** in the menu, or Stop and Start.

## Upstream connection

Each `ssh` and `openconnect` upstream has a row with the state of its connection:

| Glyph | Meaning                                                                                       |
|-------|-----------------------------------------------------------------------------------------------|
| `○`   | Disconnected: never connected yet, or disconnected by you. Click to connect.                  |
| `⊙`   | Connecting. For `openconnect`, approve the MFA prompt on your device. Click to abort.         |
| `☎︎`   | Waiting for you to approve the SSH key in your agent (see [1Password SSH agent](#1password-ssh-agent)). Click to abort. |
| `⚠︎`   | The last attempt failed, or the connection dropped; the window shows why. Click to retry.     |
| `◉`   | Connected. Click to disconnect.                                                               |

With **Autoconnect** on (the default), a connection also opens on its own
when a proxied request, a listener or a `via` needs it — unless you
disconnected it from the menu: then it stays down, and requests through
it fail, until you click it again. Starting a listener pinned to an ssh
upstream connects it eagerly, together with its `via`, even if either was
disconnected from the menu.

Disconnecting an upstream also takes down what depends on it: the `ssh`
upstreams that use it as `via`, and the listeners pinned to it or to one
of those. Disconnecting an `ssh` upstream leaves its `via` up. The same
happens when an `openconnect` VPN drops on its own (e.g. the server ends
the session), except that the VPN itself is not held down. Start a
pinned listener or connect the `ssh` upstream to bring the chain back.

With **Autoconnect** off, nothing connects on its own: requests use a
connection only if it is already up, so background traffic never sends
you an unexpected MFA or agent prompt. Clicking an ssh upstream brings up
its `via` VPN too.

The SSH TCP connect and handshake are bounded by 15s (45s through `via`).
While the agent holds a sign request (`☎︎`), the bound is 60s instead, so
there is time to approve it. Requests that queue behind a failed attempt
get its error rather than each retrying in turn.

### 1Password SSH agent

1Password [suppresses its approval prompt](https://developer.1password.com/docs/ssh/agent/authorization/) when the
requesting app is not in the foreground. A menu bar app never is on its own, so Dockprox brings itself to the front
just before it asks the agent to sign. The prompt then pops up. Afterwards, Dockprox hides itself again, and focus
returns to the app you were using. This happens on every new SSH connection, so you may see a short focus flicker even
when 1Password already remembers the approval.

This needs Dockprox to run as `Dockprox.app`: macOS only grants the activation through Launch Services, which needs the
app bundle.

If macOS refuses the activation, 1Password shows an indicator dot on its menu bar icon instead of the prompt. While the
upstream shows `☎︎`, open the 1Password menu and select **SSH request waiting** to approve it.

1Password remembers the approval for Dockprox until it locks or quits, or for the time set under **Settings → Developer
→ Remember key approval**. Checking **Approve for all applications** in the prompt covers Dockprox too.

### 1Password data access

An `identityAgent` socket from 1Password and `op://` secrets both live in 1Password's data, which macOS protects from
other apps. Give Dockprox **Full Disk Access** under **System Settings → Privacy & Security → Full Disk Access**, then
quit and reopen it. **Settings** shows whether it has access, with **Open System Settings** when it does not. The
terminal CLI does not need this, because your terminal app holds that permission.

The narrower "Data shared by 1Password and affiliate apps" switch under **Privacy & Security → Dockprox** does not work
for Dockprox's ad-hoc signature: macOS turns it off again on the next read. Until Dockprox has access, the connection
shows **Blocked by macOS**, and the window and the menu's alert offer **Open Full Disk Access**. `op` reports the block
as "not signed in", which it also does when **1Password → Settings → Developer → Integrate with 1Password CLI** is off.

Full Disk Access is tied to the build's code hash too. An ad-hoc signed build (`make package.menubar` without
`CODESIGN_IDENTITY`) gets a new one on every build, so allow it again after a rebuild.

## Forward status

A `forward` upstream has no connection of its own, so the window shows whether its configured `addr` accepts a TCP
connection: "Answering" or "Not answering". The endpoints are probed when the window opens, after a config change, and
whenever the window becomes visible again, each capped at 500ms — never on a background timer. A successful dial only
proves something is listening on that address; it does not check that the backend behind it is healthy.

## Responsiveness

Menu clicks are dispatched on the macOS UI thread, so connecting and disconnecting run on a background goroutine
instead — the menu bar stays responsive while it works, and a second click while one is in flight is ignored.

Shutdown waits are bounded: **Stop** and stopping a tunnel wait at most 5s for the listener's accept loop to return.
Cancelling already closes the listener, so this deadline only matters if that goroutine is wedged — exceeding it logs a
warning and gives up the wait rather than freezing the app, and the proxy is stopped either way. One deadline covers the
proxy and all tunnels together, so N tunnels cannot stack N timeouts.

## Isolated Chrome

**Launch Chrome**, in the menu bar menu or on the window's **Chrome** page, launches Chrome against the proxy's listen address without touching your own Chrome
profile. It needs the proxy running:

```sh
open -n -a "Google Chrome" --args \
  --proxy-server=http://<listen addr> \
  --proxy-bypass-list='<-loopback>' \
  --user-data-dir=~/Library/Application\ Support/dockprox/chrome \
  --no-first-run --no-default-browser-check
```

`-n` forces a separate instance — without it macOS just activates an already-running Chrome and discards the flags, so
the proxy and the isolated profile would be silently ignored.

The separate `--user-data-dir` means this instance keeps its own cookies, logins and extensions, and runs alongside your
normal Chrome. The profile directory persists between launches; delete it to reset the instance.

`--proxy-bypass-list=<-loopback>` removes Chrome's built-in loopback bypass, so rules matching hosts that resolve to
`127.0.0.1` (e.g. `*.local.gd`) still go through the proxy.

Both the browser and extra flags are configurable via an optional `chrome` section in the config:

```yaml
chrome:
  # App name, bundle ID, or .app path — anything `open -a` accepts.
  # Default: Google Chrome.
  app: Google Chrome
  # Extra flags, appended after the flags above (so they win).
  flags:
    - --incognito
    - --window-size=1280,800
```

::: info Why `open` and not the binary directly Executing the binary inside `Google Chrome.app` makes macOS gate the
call behind the **App Management** permission, prompting *"dockprox needs permission to update or delete other
applications"*. Nothing is being modified — that is just the generic wording macOS uses for any write, rename, or exec
against a path inside an app bundle. Because the app is only ad-hoc signed, the grant does not stick and the prompt
returns after every rebuild. Going through `open` hands the launch to LaunchServices, so Dockprox never touches the
bundle and no permission is needed.
:::

Changes to the `chrome` section apply at the next **Launch Chrome**; saving the config is enough.

::: warning Incognito and the profile
`--incognito` still uses the `--user-data-dir` above, but discards session state on exit — so logins do not persist
between launches.
:::

## See also

- [Configuration](./configuration.md)
