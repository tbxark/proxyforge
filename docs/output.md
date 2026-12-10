# Generated output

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

## Outputs

| File | Purpose |
|---|---|
| `server/<name>/sing-box/config.json` | sing-box config deployed to the server (includes the snell inbound) |
| `client/sing-box/<name>.json` | `{ "outbounds": [...] }`, matches the existing self_host / self_pro subscriptions |
| `client/clash/<name>.yaml` | `proxies:` list, used as a mihomo proxy-provider. Snell is left out: mihomo takes snell v1-v5 only |
| `client/surge/<name>.conf` | `[Proxy]` section. Lines are converted by sub-store-convert; VLESS lines are written by hand |
