# Development

## Setup

For development, install Node.js and pnpm, then run `make prepare` and
`make dev`. Run `pnpm --dir web build` after changing the UI and include the
updated `internal/webui/dist/` files in the commit. `make install` rebuilds the
UI before installing from a local checkout.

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
