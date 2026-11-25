# Proxy Graph

Describe your proxies as a graph: proxy nodes, servers, and subscriptions connected by edges. One graph produces the **sing-box server configs** and the **client subscriptions**, and also handles deployment, restarts, the firewall (ufw), and connection tests.

- **Go backend, web UI only renders.** The `proxygen` binary reads and writes local files, validates the graph, generates configs, deploys over ssh, runs probes, and serves an HTTP API. `web/` (Vite + React) draws the canvas and panels. Every edit calls `/api/compile`, so the generated results come from the backend.
- **Vite in development, embedded in production.** `make dev` runs the Go backend and Vite together with hot reload (Vite proxies `/api`). `make install` builds the web UI and embeds it into the `proxygen` binary with `go:embed`, so one file is the whole tool.
- **All data lives in `~/.config/proxygen/`** (directory mode 700; override with `PROXYGEN_HOME`). `graph.json` is the single source of truth (mode 600). `out/` is the default output directory for `generate`.
- **Two ways to edit the same file.** Edit the JSON directly for small changes, or use the web canvas for larger ones. The web UI watches the file for external changes.
- **CLI and web share one code path** (`internal/ops`), so deploying from the web does exactly what `proxygen deploy` does.
- **Scope:** trojan, hysteria2, anytls, snell, vless, vmess, shadowsocks, and tuic (sing-box >= 1.14), plus local SOCKS and mixed inbounds. WARP exit, exit groups that reuse nodes from other servers, and three client formats (sing-box, Clash, Surge). Every protocol listens directly on its own port. Supply certificates at `/etc/sing-box/cert.pem` and `key.pem`, or configure their paths on each server.

## Quick start

Install with Go 1.27 or newer. The Go binary directory (normally `~/go/bin`)
must be on your `PATH`. The prebuilt web UI is included in the Go module, so
installing it does not require Node.js or pnpm:

```sh
go install github.com/tbxark/proxy/cmd/proxygen@latest
proxygen
```

For development, install Node.js and pnpm, then run `make prepare` and
`make dev`. Run `pnpm --dir web build` after changing the UI and include the
updated `internal/webui/dist/` files in the commit. `make install` rebuilds the
UI before installing from a local checkout.

To try generation without a server, use the sample from a repository checkout
in an isolated home:

```sh
mkdir -p /tmp/proxygen-demo
cp examples/starter.json /tmp/proxygen-demo/graph.json
PROXYGEN_HOME=/tmp/proxygen-demo proxygen generate
```

Inspect `/tmp/proxygen-demo/out/`, or run `PROXYGEN_HOME=/tmp/proxygen-demo
proxygen` to explore the graph in the UI. The example uses a reserved IP,
placeholder domain and password; it is not a working server configuration.
Before real use, replace them with your own values, use a trusted certificate
matching the domain, and keep certificate verification enabled. The graph and
generated files contain passwords. Remove the demo directory when finished.

For deployment, configure an SSH alias and an existing remote Docker container
first; see [Deployment](#deployment). `make dev` starts the development UI.
Run `proxygen doctor` to check the local graph, embedded UI, and SSH availability.
It does not connect to servers or check their certificates, Docker, or firewall.
Use `proxygen doctor --remote --server NAME` to check SSH, the configured Docker
container, config directory permissions and the running sing-box version. This
does not validate certificates or external port reachability.

## Full client configs

A subscription only contains nodes. A **full client config** (proxy groups, DNS, inbounds, rules) is produced by a **template** plus **wires** on a separate canvas. It is independent of the proxy graph. The web top bar switches between "Proxy nodes" and "Configs". Both data sets live in `~/.config/proxygen/configs.json`, which you can also edit by hand.

- **Templates** (open a config node by double-clicking it on the Configs page; changes save immediately). A template has a body (Go `text/template`) and named **slots**. Reference slots in the body with `{{ .Slots.<name> }}`. Each slot has a type and a **default**:
  - **Text**: a string, e.g. a per-platform Clash header or shared hosts.
  - **Rules**: a Surge-style rule list. Templates use `.Clash` (`rule-providers` and `rules`), `.Surge`, `.SingboxRules`, and `.SingboxRuleSet`. Under Advanced on a Rules node (or top-level `rules` in `configs.json`), set optional `downloadDetour` and URL rewrites (`clashRewrites`, `singboxRewrites`; by default `/Surge/` paths rewrite to `/Clash/` and `/SingBox/` while preserving query tokens).
  - **Subscription link**: has a format (sing-box, Clash, or Surge). Use `.URL`. For sing-box and Surge links, the Go side fetches the content and exposes `.Names` (node names), `.Outbounds` (sing-box), and `.Lines` / `.Text` (Surge `[Proxy]` lines). Node names can get a prefix and have emoji stripped. Clash links pass only the URL, and the client fetches it.
  - Functions: `json`, `indent n`, `list`, `concat`, `join`. sing-box output is validated as JSON and re-indented. Surge output is checked for duplicate proxy or group names, empty groups, group members that don't exist, and rules that reference missing policies, since Surge rejects all of these.
- **Configs canvas** (Configs page): add Subscription link, Rules, and Text nodes (name them and fill in content), then add a Config node. Pick a template and an output file name. Each template slot is an input port; connect nodes to them. Connections must match types (text to text slots, rules to rule slots, sing-box links to sing-box slots). **Unconnected slots use the template default.** One Clash template is enough for mac, win, and tproxy: the header is a text slot, and each config connects its own text node. Supports undo/redo (`Cmd/Ctrl+Z`, `Shift+Cmd/Ctrl+Z`), 20px grid snap, node duplication, and right-click context menus.
- Subscription content is cached in `~/.config/proxygen/cache/`. Web previews use the cache; "Refresh subscription" re-fetches. The CLI re-fetches by default; `--offline` uses only the cache.
- CLI: `proxygen configs [--only NAME,...] [--out DIR] [--offline] [--stdout]`. The default output is `~/.config/proxygen/out/configs`, changeable in the "Output" tab. If any config fails to render, **no files are written**.

## Code layout

```
cmd/proxygen/       CLI entry point, one file per command
                    (serve, generate, configs, bundle, backup, deploy, firewall, test, rollback, status, doctor, path)
cmd/bundle-server/  standalone binary on the server that serves encrypted bundle downloads
internal/
  graph/       proxy graph logic (no side effects): model, parsing, validation, sing-box and subscription generation
  configs/     full client configs (no dependency on graph): template rendering, rule sets, Surge checks
  convert/     Surge lines and mihomo proxy lists via embedded Sub-Store converter
  deploy/      remote scripts as strings (testable): preflight, upload, check, replace, health check,
               rollback, ufw
  jsonobj/     JSON objects that keep key order
  issue/       issue reports shared by graph and configs
  ops/         execution: ssh, subscription fetch and cache, deploy/rollback/firewall flows (event stream), job queue
  probe/       connection tests with an embedded sing-box library; in-process, no local sing-box needed
  server/      HTTP API (/api/state, /api/compile, /api/configs, /api/jobs, ...) and static web serving
  store/       read/write of ~/.config/proxygen (graph.json, configs.json; permissions, revisions)
  backup/      encrypted backups with SSH public keys (age) and restore
  bundle/      encrypted distribution: packing, HKDF-SHA256 + AES-256-GCM, token file (key.json), HTTP server
  atomicfile/  atomic file writes
  webui/       go:embed of the built web UI (dist/, output by Vite)
deploy/bundle/   systemd unit and Caddy snippet for bundle-server
web/             Vite + React UI (frontend only), organized by feature:
                 src/app/       entry, routing, page assembly
                 src/features/  graph (canvas, nodes, panels, state), configs (page, templates), deploy (panel, jobs)
                 src/shared/    shared UI components, layout, API client, utilities
```

Dependency rules: in `web/src`, `shared` does not depend on `features`; `deploy` depends on `graph` (the deploy panel uses compiled graph output); `graph` and `configs` do not depend on each other; `app` assembles everything. In Go, the only dependencies among `graph`, `configs`, and `deploy` are graph -> deploy, jsonobj, issue, and configs -> jsonobj, issue.

**Snapshot tests:** `internal/graph/testdata/` holds snapshot files generated from the graph in `fixtures_test.go`. The graph file format, validation messages, and every generated file (including JSON field order) must stay byte-identical. After an intentional change, run `go test ./internal/graph -update` and review the diff.

## Drawing the graph

### Connection colors: one color, one job; any two matching ports connect

Three rules decide every wire:

1. **A color is a job**, and the four colors are the four card colors (see below).
2. **A wire has the color of the ports it joins**; ports of different colors never connect.
3. **Any output may connect to any input of the same color**, with no other restriction (except that a wire cannot close a loop). Cards that pass a color on, with an input and an output of the same color (deploy set, exit set, split), therefore **chain without limit**.

| Color | Role | Connects |
|---|---|---|
| Blue (Proxy) | **Deploy**: deploy a proxy to a server | Proxy or deploy set "Deploy" port -> server "Proxy node" port, or another deploy set |
| Yellow (Exit) | **Exit**: a proxy uses an exit | Proxy or exit set "Exit" port -> Direct / WARP / exit group, or another exit set |
| Purple (Server) | **Exit group member**: which servers' nodes make up an exit group | Exit group "Member servers" -> server "Used by exit group" |
| Green (Output) | **Client node**: a server's nodes sent to clients | Server "Client nodes" or any split output -> subscription or another split |

All edges run left to right. The color table is defined in one place (`handleTone` in `web/src/features/graph/model/graph.ts`, mirrored by `connectionPoints` in `internal/graph/wires.go`), and tests check that any output and input of the same color can connect and that each color maps to exactly one role. A wire that would close a loop (a split wired back into itself through other splits, for example) is refused on the canvas, and reported as an error and ignored in a hand-edited file.

### Card types and colors

Each card belongs to a type based on what it does. Each type has one color (used for the card header, minimap, and frames; the "Add node" menu is grouped the same way):

| Type | Color | Cards |
|---|---|---|
| Proxy | Blue | Proxy node, deploy set |
| Server | Purple | Server |
| Exit | Yellow | Direct exit, WARP exit, exit group, exit set |
| Output | Green | Split (split by exit, protocol, transport, port, name, or deploy set), client subscription |

Connection ports use the same four colors (see above), so a wire between cards of one type has that type's color.

Types are defined by `CATEGORY_OF` in `web/src/features/graph/model/graph.ts`; colors are in `web/src/features/graph/nodes/categories.ts`.

### Nodes

| Node | Purpose | Ports (left in / right out) |
|---|---|---|
| **Proxy node** | Protocol, username, password (PSK for snell, key for shadowsocks), UUID for vless, vmess, and tuic, **port spec** (`443`, `989, 1989`, `9000-9005`). Advanced: export its client nodes locally (format, file name, output directory) | Out: blue deploy, yellow exit |
| **Deploy set** | Combine the deploys of **many proxies** into one operation (see below). The ports show how many proxies reach it (through any chain of sets) and how many servers it deploys to, as counted by the backend | In: blue deploy; Out: blue deploy to servers or other deploy sets |
| **Exit set** | Combine the exit of **many proxies** into one operation. The ports show how many proxies reach it and the exit it uses | In: yellow exit; Out: yellow exit to an exit or another exit set |
| **Server** | Name, domain, IP, ssh alias. Enable toggle in the title bar. "Generate server config" toggle (on by default) and output directory | In: blue deploy, purple used-by-exit-group; Out: green client nodes |
| **Direct exit** | Leave directly from the server, not through another proxy. Same as "no exit", just made explicit | In: yellow proxies using it |
| **WARP exit** | socks5 (default 127.0.0.1:2080) | In: yellow proxies using it |
| **Exit group** | Nodes from connected servers form a `urltest` (auto-pick fastest) or `selector` (manual) | In: yellow proxies using it; Out: purple member servers |
| **Split** | Split the nodes that reach it (from servers, or from the outputs of other splits) by exit, protocol, transport, port, name, or deploy set. Each output shows a node count | In: green client nodes; Out: green, one per bucket |
| **Client subscription** (output) | File name, format (sing-box, Clash, or Surge), optional protocol filter, optional extra raw nodes | In: green all nodes of a server, or one output of a split |
| **Frame** | **Layout only** (see Canvas). No ports; does not affect wiring or output | None |

- Proxy -> server: deploys to that machine. One proxy can connect to several servers. **Each port** produces one inbound and one client node.
- Proxy -> exit: connect a direct exit, WARP, or an exit group, and the proxy's traffic leaves that way. A proxy can have only one exit. No exit connected means direct.
- Subscriptions take nodes from a **server** (server -> subscription), not from a proxy.
- **Client node names are fixed as `server-[exit-]protocol-port`**, for example `SG-Trojan-8400` or `HK-far-out-AnyTLS-7200`. The exit part is the relay node's exit tag (such as `far-out`); through WARP it is `WARP`; direct has no exit part. The names are the same in sing-box, Clash, and Surge.
- **Custom node name:** a proxy's "Node name" replaces the protocol part, e.g. `SG-Netflix-8400` instead of `SG-Trojan-8400` (each port keeps its own number, so a multi-port proxy still gets unique names). Two proxies that end up with the same name on one server are an error.
- **Node list order:** servers and proxies both have a `weight` (default 0, may be negative). A node's weight is the **sum** of its server's weight and its proxy's weight; the client list sorts by that descending, then by server name for equal weights, then by node name. The same protocol cannot reuse the same port on one server, so names are unique; a clash with a manually added raw node is an error.
- **The server "Enable" toggle** is in the node's title bar. When off, all config is kept, but the server **is not generated, deployed, included in subscriptions, used as exit group members, or counted in port conflict checks**. Its incomplete fields are not validated. Turn it back on to restore it. Useful for taking a machine offline temporarily.
- A server **generates** its own sing-box config by default (the node shows the ports to open on deploy). With "Generate server config" off, nothing is generated or deployed, but its nodes still appear in subscriptions. Problems show directly on the node (red border); "Output -> Issues" points to them.
- **Each node shows whether it listens on TCP, UDP, or both** (trojan, anytls, vless, and vmess: TCP; hysteria2 and tuic: UDP; snell, shadowsocks, socks, and mixed: TCP and UDP). It lists the `port/protocol` it uses, and server nodes total all ports they use, including ports deployed through a deploy set. TCP and UDP on the same port number don't conflict; duplicates on the same transport are errors.
- **Local inbound (socks / mixed):** choose protocol `SOCKS5` for a SOCKS5 inbound listening only on `127.0.0.1` (`mixed` is SOCKS5 + HTTP), for programs on the server. For example, a `mixed-in` on 127.0.0.1:9870 that exits through `common-out`: create a local inbound node, port `9870`, deploy it to that server, and connect its exit to `common-out`. Username and password are optional (fill in both or neither). It **does not open the firewall, is not in subscriptions, and has no client node**. To listen on another address, set `{ "listen": "0.0.0.0" }` under Advanced -> inbound fields (then open the port yourself and set a password).
- A proxy node only knows its own info (protocol, port, password). Domains and similar settings belong to the server and show on the server node.
- Common settings appear directly on the node. Everything else (extra inbound fields, certificate paths, container, path, wildcard domain) is under "Advanced".

### Deploy sets and exit sets: many proxies sharing one deploy or exit

Deploy and exit are **independent** dimensions, so sets come in two kinds, each handling one thing:

```
proxies x10 -blue deploy-> deploy set -blue-> servers A, B     one wire decides which servers all 10 deploy to
proxies x7  -yellow exit-> exit set -yellow-> exit group us-out    changing the exit means moving this one wire
```

- The same proxies can go into different sets. For example, 5 proxies deploy to `cn`, 3 of them exit via group `home`, and 2 via group `proxy`: one deploy set plus two exit sets. You don't have to split deploys just because exits differ.
- Proxies that go **direct** don't need an exit connection (the node shows "Exit (default direct)"), so they need no exit set. To draw it explicitly, use a "Direct exit" node.
- Colors don't mix: blue goes only into deploy sets, yellow only into exit sets. Sets of the same color chain: a deploy set can feed another deploy set, and an exit set another exit set.
- If a proxy connects to a server directly and also through a deploy set, it deploys only once.
- A proxy ends up with one exit: connecting its own exit and an exit set's exit at the same time is an error. An exit set's exit can connect to only one thing.
- Unlike a frame, a set is a **node** with ports that affects generation. A frame only affects layout on the canvas.
- **Batch wiring:** box-select several nodes of the same type (for example, a batch of proxies), then drag from a port of one of them. All selected nodes connect.

### Domains

Enter the **domain** on the server node (`cdn-us.example.com`). If there is no domain, clients connect to the IP directly.

Wildcard domains are optional and folded under the node's "Advanced". Set the domain to `*.sg.example.com`, and each port gets its own hostname from a **domain rule**, default `{port}` (`{port}` and `{protocol}` are available): port 8400 -> clients connect to `8400.sg.example.com:8400`. Clients check that certificate against the name they dial. A self-signed certificate has to be trusted by each client, or the server can set `skipVerify`. The generated connection addresses are also shown under "Advanced".

### Split: divide one server's nodes into several subscriptions

Server A has 10 nodes: 7 direct and 3 through exit group `us-out`. To make two subscriptions:

```
server A --> split --+- direct  --> subscription direct
                     +- us-out  --> subscription pro
```

1. Add a **Split** node and connect server A to its input.
2. Each output of the split node has an output port (direct, WARP, and each exit group), with a count of its nodes.
3. Connect the needed outputs to different subscriptions. Outputs you don't connect are not published on that path.

**Splits chain without limit.** The output of any split (whatever its mode) can feed the input of any other split, which then divides only the nodes that reached it: for example server -> split by exit -> (the `us-out` output) -> split by protocol -> (the `trojan` output) -> split by port -> subscription. Each split's preview shows only what reaches it. A node reached through several routes is still published once per subscription.

Servers you don't need to split still connect directly to a subscription and get all their nodes. One node can appear in several subscriptions (for example, a full subscription plus category subscriptions) without duplication. A subscription can also take several outputs and uses their union. Deleting an exit node removes the wires from a split-by-exit output that named it. The split's mode chooses the buckets: exit (the default), protocol, transport, deploy set, or rules on port or node name. Port and name rules take the first match; nodes that match none go to an "other" output.

**Split by deploy set** has one output per deploy set on the canvas. A proxy is in every set it was deployed through (a proxy wired into set A, which feeds set B, is in both outputs), and a proxy wired to a server without any set is in "No deploy set". Use it to publish "everything this batch deployed" as its own subscription. Deleting a deploy set removes the wires from the split output that named it.

### Exit groups: use other servers' nodes as exits

Example: US and SG each have several entry points. Server CN's entry A should leave through **all of US's nodes**, and entry B through **all of SG's nodes**.

1. Create two exit groups: `us-out` and `sg-out`.
2. Connect server **US** to `us-out`'s "Member servers", and **SG** to `sg-out`'s "Member servers".
3. Connect CN's entry A's "Exit" to `us-out`, and entry B to `sg-out`.

Members = each **port** of nodes on the connected servers that do not themselves go through an exit group (filterable by protocol, including snell). The exit group node shows how many nodes each member server contributes. A server is never its own member. Nodes that already go through an exit group are not members, which prevents cycles.

## Side panel

- The "Node / Output / Deploy / Issues" tabs in the top bar share **one** panel: only one is shown at a time, and clicking another replaces it. Click the active tab to collapse. The canvas makes room, and panels never overlap.
- Double-click a node, or right-click -> "Edit details", opens Node. The server's "Deploy this server..." switches to Deploy and targets only that server.

## Canvas

- Drag on empty space to box-select. Shift or Cmd-click for multi-select. Cmd+A selects all. Esc clears the selection. Delete removes the selection.
- **Selecting a frame (click its header) selects all its members.** Align, distribute, and compact act on the members directly, and the frame re-wraps them afterward.
- **Selecting a frame together with other nodes treats the frame as one object:** align, distribute, and arrange move the whole frame, and members keep their relative positions. Selecting only one frame (or only its members) arranges the members inside it.
- With two or more nodes selected, an alignment toolbar appears: left / center / right, top / middle / bottom, horizontal / vertical distribute (3 or more), and horizontal / vertical compact. There is no global auto-layout.
- The top bar's "Snap to grid" snaps dragged nodes to a 20px grid.
- **Frames (Cmd+G):** select nodes and choose "Group" (a single node works too, via right-click or Cmd+G). This draws a titled frame around them. You can drag them together (drag the header) and collapse them. **Only cards of the same type can be grouped.** If the selection mixes types, "Group" is disabled. Frames have no color picker and use the color of their card type; the title defaults to the type name. **Frame size is not manually adjustable; it always wraps its members.** Drag a card onto a frame to add it, and drag a member out of the frame to remove it; content growing resizes the frame on release. Without dragging, right-click a card and use "Add to group" / "Move to group", or right-click a member and "Remove from group". Selecting a frame together with other cards and pressing Cmd+G adds those cards to that frame instead of making a new one.
  "Ungroup" (Shift+Cmd+G, or the header button) keeps the nodes. **Frames are only for layout: no ports, no effect on wires, deploys, or generated output.** Positions of members inside a frame are saved relative to the frame.
- Wires are always drawn under cards, so they never cover card content.
- **Cmd+S / Ctrl+S** saves the graph immediately (without waiting for autosave) and shows the result. It does not open the browser's "Save page" dialog.
- **Undo / redo:** Cmd+Z / Shift+Cmd+Z (Ctrl on Windows and Linux; Ctrl+Y also works). The top bar has buttons too. History records the graph itself (nodes, wires, positions, fields), not selection or automatic frame resizing. Continuous typing and a single drag each count as one step. Reloading the graph from disk (external edit) clears history. Cmd+Z inside an input field still undoes the input.
- **Context menus:**
  - Empty canvas: add a node here, undo / redo, select all, fit view, snap to grid.
  - Node: duplicate, select nodes of the same type, disconnect all wires, delete; add to / move to / remove from group. Servers can be disabled/enabled and written out to files. Subscriptions can write their files. With several nodes selected: group, align, and arrange.
  - Frame: collapse / expand, arrange members, ungroup.
  - Wire: delete wire.
- Panning: two-finger scroll, middle-mouse drag, or hold Space and drag (right-click is reserved for the menu).

## Daily tasks

| Task | How |
|---|---|
| Add a port | In JSON, change `"ports": "8400"` to `"8400, 9400"`, or edit it on the node |
| Change a password | Edit the `password` on the proxy node |
| Add a server | Copy a server node, change its name, domain, and ssh alias, then connect proxies to it |
| View the generated output | Web "Output" tab (the "Write all" button writes every file to one directory; an empty directory means `~/.config/proxygen/out/`, and the browser remembers it), or `proxygen generate` (writes to `~/.config/proxygen/out/`; `--out` picks another directory) |
| Go live | Web "Deploy", or `proxygen deploy --server SG` (omit `--server` for all) |
| Sync firewall | Web "Deploy -> Firewall", or `proxygen firewall --server SG` (omit `--server` for all; supports `--dry-run`) |
| Roll back | Web "Deploy -> Rollback", or `proxygen rollback --server SG` |

## Deployment

For each server that has an ssh alias and "Generate server config" on, these steps run in order, using only ssh:

1. **Preflight:** the container exists and the directory is writable. If any check fails, the server is not changed.
2. **ufw: open new ports first** (see Firewall).
3. Upload to `<path>.new` -> run `sing-box check` using the same image as the running container -> back up to `<path>.bak` and replace (permissions preserved) -> `docker restart <container>` -> **health check** (running and not restarting again) -> if unhealthy, **automatically roll back**.
4. **ufw: after health is confirmed, delete ports that are no longer needed** (during rollback, the old ports are still open).
5. When everything is done, run a connection test over **nodes published to subscriptions** on those servers using the embedded sing-box.

`proxygen deploy` prints the plan and asks for confirmation. `--dry-run` only prints (it also reads ufw's pending changes without modifying anything). Use `--yes` in non-interactive environments. If validation fails, no server is touched.

If the ssh user is not root (a Google Cloud login, for example), turn on **Run commands with sudo** on the server node (`"sudo": true` in `graph.json`). Every remote command (docker, ufw, writing the config) then runs through sudo.

- **Passwordless sudo** (Google Cloud OS Login with `roles/compute.osAdminLogin`, or the `google-sudoers` group): nothing more to do. Without a password, sudo runs as `sudo -n`, which never asks; if it would need one, the job stops with an error that says so.
- **sudo asks for a password**: the Deploy panel shows a **sudo password** field when a server has sudo on, and the CLI (`deploy`, `rollback`, `firewall`, `doctor --remote`, `status`) prompts for it without echo. The password is never saved: the web UI keeps it in page state and sends it with the job request; the CLI keeps it in memory. It is not part of job events or logs. On the server it travels over the ssh connection's stdin (never on a command line, so it does not show in `ps`) and is handed to `sudo -S` only if sudo actually asks. Leave it empty for passwordless sudo.

Defaults: container `sing-box`, config `/etc/sing-box/config.json` (changeable under Advanced on the server node). The container must mount the config directory at the **same path**. sing-box on the server must be >= 1.14.0 (for the snell inbound).

**If a deploy is interrupted** (Ctrl-C, killed background process, network drop), the local ssh session ends and the remote may be partway through: `<path>.new` may remain, or the config may be replaced but not yet restarted. Any of these states can be fixed by running `proxygen deploy` again (the upload overwrites `.new`, and a failed health check still rolls back automatically), or by running `proxygen rollback` to restore `.bak`. Jobs started from the web behave the same way: if the background process exits, it is interrupted, and you handle it the same way after restarting.

### Deploying from the web

The "Deploy" tab in the top bar opens the deploy page in the side panel. **You don't have to deploy all servers at once.**

1. **Each server has its own row and buttons:** "Preview", "Deploy", "Firewall", and "Rollback" (inline icons). Clicking a row only affects that server. Each row shows the `port/protocol` it will open, and clicking the name locates it on the canvas.
2. To act on several servers, check their boxes; "Preview selected / Deploy selected / Firewall selected / Rollback selected" appear below. By default **none are selected**, so other servers are never touched by mistake.
3. **Preview (read-only):** reads the current server config and compares it line by line with the config to be deployed (changes expand as a diff: removed lines in red, added in green). It also lists the ufw ports to add or remove. A first deploy notes that no config exists on the server yet. The CLI equivalent is `proxygen deploy --dry-run`.
4. **Deploy / Firewall / Rollback** first show a confirmation that states what will happen on which servers (Deploy and Firewall dialogs also offer a dry-run preview first). Then **live progress** shows each server's steps: preflight, opening ports, upload, config check, apply and restart, health check, and port cleanup. Failed steps expand automatically with the reason. The connection test results appear at the end.
5. **Options** (collapsed by default; summary shown in the title): sync firewall (on by default), prune unmanaged ufw rules (off by default; use with care), test connections after deploy (on by default).
6. **Starting from the canvas:** the server node's "Deploy this server..." or right-click server -> "Deploy this server..." / "Sync firewall...". This opens the panel targeting only that server, with a confirmation.
7. Servers without an ssh alias only generate configs. They are listed under "Generate only, cannot deploy here". If there are errors, the top of the panel explains and offers a one-click jump to "Issues".

- Deploys use the **graph file on disk**, so a deploy can start only after the save completes (the top bar shows "Saved") and the graph has no errors.
- Only one job runs at a time. After a page refresh, the UI reattaches to the running (or most recent) job, so progress is not lost.
- Jobs run in the Go backend using your local ssh config (aliases, keys, and jump hosts work as usual). The web UI only starts and displays jobs. The backend listens only on 127.0.0.1 by default and accepts only same-origin requests, so other web pages or outside processes cannot trigger a deploy.

## Local file output

Server nodes, client subscription nodes, and proxy nodes each have an **output directory**. If set, the generated files are **also written locally**. If empty, nothing is written.

| Node | Files written |
|---|---|
| Server | `<dir>/config.json` (each server sets its own directory; two servers pointing at the same directory is an error) |
| Client subscription | `<dir>/<name>.json`, `.yaml`, or `.conf`, depending on the chosen format |
| Proxy node | `<dir>/<file name>.json`, `.yaml`, or `.conf`, depending on the chosen format. The content is this proxy's client nodes on each server it is deployed to (not written if undeployed or if "Publish to subscription" is off). If the file name is empty, `protocol-port` is used, e.g. `trojan-8400-9400` |

- `~` is the home directory. Relative paths are resolved from `~/.config/proxygen/`, not the command's working directory.
- The "Write N files" button on a node writes immediately using the canvas's current content (no save needed). `proxygen generate` writes every node that has a directory (it still writes a copy to the default `~/.config/proxygen/out/`; with `--out`, everything goes to `--out` and node directories are skipped).
- "Auto-write after save" (off by default) writes again every time the graph is saved in the web UI. If the graph has errors, nothing is written. It only triggers on web saves, not on edits to `graph.json` in an editor.
- With graph errors, nothing is written. Files are written to a temp file and renamed, with mode 600 (they contain passwords). Only files the tool generated are written; other files in the directory are left alone. Old files left behind after dropping a format from a subscription are **not** deleted automatically. If two nodes would write different content to the same file, that is an error.

## Firewall (ufw)

- 22/80/443 are always allowed. The tool **never adds or removes** them.
- Other ports come from the graph: any port needed is opened (`8300/tcp`, `8600/udp`, ...), and any no longer needed is removed.
- Rules the tool adds carry the comment `proxy-graph`. It **only removes rules it added**; manual rules are left alone.
  To also remove existing non-tool single-port rules on a server (for example, after migrating from an old config), add `--prune-unmanaged`. Port ranges and 22/80/443 are still left alone. Preview first with `proxygen deploy --dry-run --prune-unmanaged`.
- If ufw is not installed or not enabled, the step is skipped automatically. `--no-firewall` disables it entirely. `proxygen firewall` syncs only the firewall.

## Connection tests

`proxygen test` (or automatically after a deploy) creates an outbound for each **subscription-published node** (excluding local `socks`/`mixed` inbounds and proxies with "Publish to subscription" turned off) using the embedded sing-box library (no local sing-box install needed). Each node's connection routes only to that node (everything else is rejected, so nothing can "succeed" by connecting directly). It then requests `https://www.gstatic.com/generate_204` through each node. `--node` tests only some nodes, `--url` changes the test URL, and `--timeout` sets the timeout in seconds. If any node fails, the exit code is non-zero.

Failed nodes report the cause directly (for example `quic: transport closed: connection refused`; for timeouts, whether it stalled at connecting to the node, the TLS handshake, or waiting for a response) and show sing-box's log for that node. `--verbose` (`-v`) shows timing for every node (connect / TLS handshake / first byte) and the logs. The embedded sing-box version is pinned in `go.mod` and registers the protocols a subscription can publish (trojan, hysteria2, anytls, snell, vless, vmess, shadowsocks, tuic), so the probe does not depend on whichever sing-box the server container runs. **The probe never verifies server certificates**, so a self-signed one does not make a test fail; it checks that the node answers, not that the certificate is trusted. The nodes in subscriptions keep their own `skipVerify` setting, so real clients still verify unless you turned that on.

## Outputs

| File | Purpose |
|---|---|
| `server/<name>/sing-box/config.json` | sing-box config deployed to the server (includes the snell inbound) |
| `client/sing-box/<name>.json` | `{ "outbounds": [...] }`, matches the existing self_host / self_pro subscriptions |
| `client/clash/<name>.yaml` | `proxies:` list, used as a mihomo proxy-provider. Snell is left out: mihomo takes snell v1-v5 only |
| `client/surge/<name>.conf` | `[Proxy]` section. Lines are converted by sub-store-convert; VLESS lines are written by hand |

## Encrypted distribution (bundle)

On your machine, `proxygen` edits nodes, generates files, encrypts them into one `bundle.txt`, and uploads it to the server. The `bundle-server` on the server is a standalone binary that only serves downloads, and once installed it rarely needs attention.
All settings are in `~/.config/proxygen/`:

| File | Contents |
|---|---|
| `bundle.json` | `host` (ssh alias of the bundle server), `url` (public address, the start of links), `remotePath` (path on the server, default `/etc/proxygen/bundle.txt`), `afterUpdate` (optional array of shell commands, run in order on this machine after each successful upload). Contains no secrets; can be edited by hand |
| `key.json` | `AUTH_TOKEN` encrypts the whole text and is the first segment of links. `SPECIFIC_TOKEN` encrypts files per folder prefix (`server/`, `client/`, `proxy/`, `configs/`), passed in links as `?token=`. Tokens must be at least 16 characters long (encryption uses HKDF-SHA256 + AES-256-GCM). If the file doesn't exist, tokens are generated randomly from `out/`'s top-level folders (mode 600). Folders without a `SPECIFIC_TOKEN` are protected only by `AUTH_TOKEN`, and a warning is shown |
| `bundle.txt` | Encrypted text, rewritten on each pack |
| `out/` | The folder being packed: `server/`, `client/`, and `proxy/` from `generate`, plus `configs/` (full client configs from `configs`) |

```sh
proxygen bundle init --host nodes --url https://nodes.example.com   # first time: write bundle.json
proxygen bundle publish        # each time after: generate + render configs + pack and encrypt + upload + print links
```

- `publish` runs these in order: validate the graph (stop on errors) -> `generate` (including each node's own output directory) -> `configs` (only if `configs.json` has nodes; `--offline` uses only cached subscriptions) -> encrypt `out/` -> **after confirmation**, upload over ssh (temp file + rename; the server reloads within seconds) -> print a link for each file.
  Confirmation is required before upload (`--yes` skips it; required in non-interactive use), because every client link gets the new content immediately. If `host` isn't configured, it stops before writing any file.
- The whole `out/` is packed. Old files left from deleted nodes are also packed. `publish` lists such files; delete them from `out/` yourself if needed.
- Individual steps: `proxygen bundle pack` (pack only, print links), `proxygen bundle push` (upload the existing `bundle.txt` only), `proxygen bundle links` (print links only). `--host`, `--url`, and `--remote-path` override `bundle.json` temporarily.
- `afterUpdate` in `bundle.json` runs after each successful upload (both `publish` and `push`), e.g. to refresh Surge's external resources:
  ```json
  "afterUpdate": [
    "surge-cli external-resource update YOUR_RESOURCE_ID"
  ]
  ```
  The commands run with `sh -c` in order, and the first failure stops the list. The bundle is already uploaded by then, so the command exits non-zero but the upload is kept. Nothing runs if the upload is refused or fails.
- Links look like `https://<domain>/<AUTH_TOKEN>/client/clash/<name>.yaml?token=<SPECIFIC_TOKEN>`. Wrong or missing tokens and unknown paths return `404 Not Found` by default (or `302` if `-redirect` is set).

Server side (install once): cross-compile `./cmd/bundle-server` to `/usr/local/bin/bundle-server`, install `deploy/bundle/proxygen-bundle.service` (passing `-configs /etc/proxygen/bundle.txt`), and restart it. `bundle-server` listens only on 127.0.0.1 (`-addr`, default `127.0.0.1:8092`), reads `-configs` (default `~/.config/proxygen/bundle.txt`) every `-reload` (default `2s`), and returns `404 Not Found` for unknown or unauthorized requests unless `-redirect` is passed; Caddy provides HTTPS (see `deploy/bundle/`). To update content, run `proxygen bundle publish`.

## Backup (encrypted with an SSH public key)

Back up the config that cannot be regenerated (`graph.json`, `configs.json`, `key.json`, `bundle.json`) into **one file**, encrypted with your SSH public key (for example, the one you uploaded to GitHub). Backing up needs no passphrase, and the output can go anywhere (iCloud Drive, a private git repo, a USB drive). Only the matching **private** key can open it. It uses the [age](https://age-encryption.org) format, which is built in, so nothing extra needs installing.

```sh
proxygen backup init --recipient ~/.ssh/id_ed25519.pub --identity ~/.ssh/id_ed25519 --out ~/proxygen-backups/
proxygen backup                       # each time after: write a new encrypted backup
proxygen backup restore [--dry-run]   # new machine or after a disaster: open with the private key and restore
```

- `init` writes `backup.json` (public key, private key file path, backup directory; none of these are secret). You can also pass `--recipient`, `--identity`, and `--out` on each run. `--recipient` can be the `ssh-ed25519 AAAA...` line or a path to a `.pub` file. ed25519 and rsa are supported.
- If `--out` is a directory (or ends with `/`), each run creates `proxygen-<time>.age`. If it's a file, each run overwrites it. Backups are ASCII text, so they work well in git. Missing files are skipped. `bundle.txt` and `out/` can always be regenerated, so they are not backed up.
- `restore` picks the newest backup in `--out` by default (or use `--from`). If the private key has a passphrase, it prompts in the terminal, so a terminal is required. After decrypting, **every file is validated first** (the graph, configs, tokens, and bundle settings must all be readable by this tool, and the backup must not contain other file names). If any check fails, **nothing** is written. Then it lists new / same / differs and writes only after confirmation (`--yes` skips). Identical content is left alone; replaced files keep a `<name>.bak`. Files are written atomically with mode 600.
- If the private key or its passphrase is lost, the backup cannot be opened. The private key itself is not backed up and is never modified by this tool.

## Snell

**Snell v6 is provided by sing-box itself** (the `snell` inbound in sing-box >= 1.14.0: `version: 6`, `psk`, `mode`). No separate `snell-server` container is needed. Configure snell nodes like any other: port range, and a PSK (12-255 bytes). The optional `mode` (`default`, `unshaped`, or `unsafe-raw`) goes under Advanced -> inbound fields and propagates to server inbounds, relay member outbounds, client subscriptions, and connection probes.
Snell nodes appear in sing-box and Surge subscriptions, not in Clash (mihomo rejects snell v6).
Leftover `engine`, `snellContainer`, and `snellPath` fields in old graph files are no longer used and are ignored.

## Web and file sync

- `proxygen serve` (or `make dev`) starts the backend. It listens only on 127.0.0.1 and rejects unknown Hosts and cross-origin requests. The web UI reads and writes `~/.config/proxygen/graph.json` and runs deploy jobs through it.
- External changes (editor, git, CLI) appear on the canvas automatically. If the canvas has unsaved changes, a conflict is shown and you choose which side to keep.
- If the file becomes invalid JSON, the web UI pauses saving and warns you, and **does not overwrite your file**. Saving resumes automatically once the file is fixed.
- If the backend is not running, the web UI shows "Cannot connect to the proxygen backend" and reconnects automatically. The graph is not kept in the browser. The only thing stored in localStorage is the last directory typed into "write everything".
- `position` in the graph file is canvas coordinates; you can ignore it when editing by hand.

## Notes

- Exit groups have one member per port, so with many ports the sing-box outbound list grows large. Use "Member protocol" to filter.
- New servers verify certificates by default, both in the UI and when a graph omits `skipVerify`. Supply a trusted certificate matching the server domain. A self-signed certificate must be trusted by each client, or set `skipVerify` to true.
- Hysteria2 defaults to `100` Mbps (`up_mbps: 100`, `down_mbps: 100`) across server inbounds, relay member outbounds, and client outputs. Set `Up (Mbps)` / `Down (Mbps)` on the proxy node (or `up_mbps` / `down_mbps` under Advanced -> inbound fields) to customize, or set both to `0` to disable bandwidth caps and use BBR.
- Surge client lines default to `ip-version=v4-only` and `block-quic=on`. Both can be changed per proxy node under Advanced (`ipVersion` / `blockQuic`), or set to `none` to omit them.
- Passwords are stored in plain text in the graph file.

## Security

- Config lives in `~/.config/proxygen/` (directory 700; graph file and `generate` output 600). The repo's `data/`, `*.graph.json`, and `out/` are in `.gitignore`. Do not commit them.
- Deploys run only over ssh. ssh aliases and container names are validated (for example, they may not start with `-`), and paths in remote commands are escaped.
- ufw only adds or removes rules tagged `proxy-graph` (unless `--prune-unmanaged` is given), and never touches 22/80/443.
- The web UI can trigger deploys, because the backend runs on your machine. So the backend binds only to 127.0.0.1 and rejects unknown Hosts and cross-origin requests. Deploys require a second confirmation in the web UI, and only one job may run at a time.
