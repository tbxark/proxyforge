# Reference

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
