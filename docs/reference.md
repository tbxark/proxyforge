# Reference

## Snell

**Snell v6 is provided by sing-box itself** (the `snell` inbound in sing-box >= 1.14.0: `version: 6`, `psk`, `mode`). No separate `snell-server` container is needed. Configure snell nodes like any other: port range, and a PSK (12-255 bytes). The optional `mode` (`default`, `unshaped`, or `unsafe-raw`) goes under Advanced -> inbound fields and propagates to server inbounds, relay member outbounds, client subscriptions, and connection probes.
Snell nodes appear in sing-box and Surge subscriptions, not in Clash (mihomo rejects snell v6).
Leftover `engine`, `snellContainer`, and `snellPath` fields in old graph files are no longer used and are ignored.

## Configuration files

Each of `graph`, `configs`, `key`, `bundle` and `backup` can use JSON or YAML independently. In `~/.config/proxygen/` (or `$PROXYGEN_HOME`), proxygen picks the first existing file for each name in this order: `.json`, `.yaml`, `.yml`. If none exists, new files default to JSON. Keep one file per name. Restart `serve` after renaming a file.

Explicit paths such as `--graph demo.yaml`, `--configs clients.yml` and `bundle pack --key tokens.yaml` select the file and its format directly. The following example starts both canvases in a new directory with YAML storage.

```sh
demo=$(mktemp -d)
PROXYGEN_HOME="$demo" proxygen serve --graph "$demo/graph.yaml" --configs "$demo/configs.yaml"
```

Use the same field names and types as in the JSON examples. Quote numeric strings such as `ports: "443"` and tokens. Use a block scalar for multiline template bodies. For example, this is a minimal `configs.yaml`:

```yaml
version: 1
templates:
  - name: basic
    format: clash
    body: |
      mode: rule
      rules: []
nodes: []
edges: []
```

Use a single mapping document with unique keys and JSON-compatible values. YAML aliases and merge keys are unsupported. Saving from the canvas rewrites the selected file in its original format and drops comments. Both canvases import JSON or YAML and offer separate JSON and YAML downloads. Generated client and server files keep their protocol-specific formats.

## Web and file sync

- `proxygen serve` (or `make dev`) starts the backend. It listens only on 127.0.0.1 and rejects unknown Hosts and cross-origin requests. The web UI reads and writes the selected graph file and runs deploy jobs through it.
- External changes (editor, git, CLI) appear on the canvas automatically. If the canvas has unsaved changes, a conflict is shown and you choose which side to keep.
- If the file becomes invalid JSON or YAML, the web UI pauses saving and warns you, and **does not overwrite your file**. Saving resumes automatically once the file is fixed.
- If the backend is not running, the web UI shows "Cannot connect to the proxygen backend" and reconnects automatically. The graph is not kept in the browser. The only thing stored in localStorage is the last directory typed into "write everything".
- `position` in the graph file is canvas coordinates; you can ignore it when editing by hand.

## Notes

- Exit groups have one member per port, so with many ports the sing-box outbound list grows large. Use "Member protocol" to filter.
- New servers verify certificates by default, both in the UI and when a graph omits `skipVerify`. Supply a trusted certificate matching the server domain. A self-signed certificate must be trusted by each client, or set `skipVerify` to true.
- Hysteria2 defaults to `100` Mbps (`up_mbps: 100`, `down_mbps: 100`) across server inbounds, relay member outbounds, and client outputs. Set `Up (Mbps)` / `Down (Mbps)` on the proxy node (or `up_mbps` / `down_mbps` under Advanced -> inbound fields) to customize, or set both to `0` to disable bandwidth caps and use BBR.
- Surge client lines default to `ip-version=v4-only` and `block-quic=on`. Both can be changed per proxy node under Advanced (`ipVersion` / `blockQuic`), or set to `none` to omit them.
- Passwords are stored in plain text in the graph file.
