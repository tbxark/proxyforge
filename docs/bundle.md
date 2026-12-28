# Encrypted distribution (bundle)

On your machine, `proxygen` edits nodes, generates files, encrypts them into one `bundle.txt`, and uploads it to the server. The `bundle-server` on the server is a standalone binary that only serves downloads, and once installed it rarely needs attention.
All settings are in `~/.config/proxygen/`:

| File | Contents |
|---|---|
| `bundle.json` / [YAML](reference.md#configuration-files) | `host` (ssh alias of the bundle server), `url` (public address, the start of links), `remotePath` (path on the server, default `/etc/proxygen/bundle.txt`), `afterUpdate` (optional array of shell commands, run in order on this machine after each successful upload). Contains no secrets; can be edited by hand |
| `key.json` / [YAML](reference.md#configuration-files) | `AUTH_TOKEN` encrypts the whole text and is the first segment of links. `SPECIFIC_TOKEN` encrypts files per folder prefix (`server/`, `client/`, `proxy/`, `configs/`), passed in links as `?token=`. Tokens must be at least 16 characters long (encryption uses HKDF-SHA256 + AES-256-GCM). If the file doesn't exist, tokens are generated randomly from `out/`'s top-level folders (mode 600). Folders without a `SPECIFIC_TOKEN` are protected only by `AUTH_TOKEN`, and a warning is shown |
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
