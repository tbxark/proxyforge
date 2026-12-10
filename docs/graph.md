# Drawing the graph

## Connection colors: one color, one job; any two matching ports connect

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

## Card types and colors

Each card belongs to a type based on what it does. Each type has one color (used for the card header, minimap, and frames; the "Add node" menu is grouped the same way):

| Type | Color | Cards |
|---|---|---|
| Proxy | Blue | Proxy node, deploy set |
| Server | Purple | Server |
| Exit | Yellow | Direct exit, WARP exit, exit group, exit set |
| Output | Green | Split (split by exit, protocol, transport, port, name, or deploy set), client subscription |

Connection ports use the same four colors (see above), so a wire between cards of one type has that type's color.

Types are defined by `CATEGORY_OF` in `web/src/features/graph/model/graph.ts`; colors are in `web/src/features/graph/nodes/categories.ts`.

## Nodes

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
| **Frame** | **Layout only** (see [Canvas](canvas.md)). No ports; does not affect wiring or output | None |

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

## Deploy sets and exit sets: many proxies sharing one deploy or exit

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

## Domains

Enter the **domain** on the server node (`cdn-us.example.com`). If there is no domain, clients connect to the IP directly.

Wildcard domains are optional and folded under the node's "Advanced". Set the domain to `*.sg.example.com`, and each port gets its own hostname from a **domain rule**, default `{port}` (`{port}` and `{protocol}` are available): port 8400 -> clients connect to `8400.sg.example.com:8400`. Clients check that certificate against the name they dial. A self-signed certificate has to be trusted by each client, or the server can set `skipVerify`. The generated connection addresses are also shown under "Advanced".

## Split: divide one server's nodes into several subscriptions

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

## Exit groups: use other servers' nodes as exits

Example: US and SG each have several entry points. Server CN's entry A should leave through **all of US's nodes**, and entry B through **all of SG's nodes**.

1. Create two exit groups: `us-out` and `sg-out`.
2. Connect server **US** to `us-out`'s "Member servers", and **SG** to `sg-out`'s "Member servers".
3. Connect CN's entry A's "Exit" to `us-out`, and entry B to `sg-out`.

Members = each **port** of nodes on the connected servers that do not themselves go through an exit group (filterable by protocol, including snell). The exit group node shows how many nodes each member server contributes. A server is never its own member. Nodes that already go through an exit group are not members, which prevents cycles.
