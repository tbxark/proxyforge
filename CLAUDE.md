# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`proxygen`: a Go CLI + local HTTP backend (module `github.com/tbxark/proxyforge`) with a Vite/React canvas UI in `web/`. A proxy graph (proxy nodes, servers, exits, subscriptions) produces sing-box server configs and client subscriptions (sing-box, Clash, Surge), and handles ssh deployment, ufw, connection probes, encrypted bundles and backups. `README.md` is a short overview; the detailed user-facing spec (node types, wiring colors, deploy flow, file formats) lives in `docs/`. Read the relevant page before changing behavior.

User data lives in `~/.config/proxygen/` (override `PROXYGEN_HOME`): `graph.json`, `configs.json`, `key.json`, `bundle.json`, `bundle.txt`, `backup.json`, `out/`, `cache/`. `graph.json` holds plaintext passwords; never commit it (`data/`, `*.graph.json`, `out/` are gitignored).

## Commands

```sh
make prepare                 # cd web && pnpm install
make dev                     # Go backend (127.0.0.1:8787) + Vite hot reload; Vite proxies /api
make install                 # pnpm build into internal/webui/dist, then go install ./cmd/proxygen

go build ./... && go vet ./...
go test ./...                              # all Go tests
go test ./internal/graph -run TestName     # single Go test
go test ./internal/graph -update           # regenerate golden snapshots (review the diff!)

cd web && pnpm test                        # vitest (src/**/*.test.ts)
cd web && pnpm exec vitest run src/features/graph/store/graph.test.ts   # single web test file
cd web && pnpm typecheck                   # tsc --noEmit (also part of pnpm build)
```

`internal/webui/dist/` is the `go:embed` target and its built UI is tracked so `go install` includes it. Rebuild and commit it after frontend changes. Go version in `go.mod` is 1.27. `.editorconfig`: spaces, LF, final newline.

## Architecture

**The backend owns all logic; the web UI only renders.** Every canvas edit calls `/api/compile`, and the output panels display what Go returned. Don't reimplement generation/validation in TypeScript.

**CLI and web share one code path.** `cmd/proxygen/` has one file per command and is thin; `internal/ops` holds the deploy / rollback / firewall / plan workflows, which never print but emit structured events (the CLI formats them as text, the web UI streams them as job progress). `internal/server` exposes them via `/api/jobs` (one job at a time) and also serves `/api/state`, `/api/events`, `/api/compile`, `/api/configs`, `/api/configs/events`. The server binds only to loopback and rejects unknown Host headers and cross-origin requests, since it can trigger deploys; preserve this.

Go package layering (`internal/`):
- `graph`: pure, side-effect-free model, parsing (defaults filled, unknown fields dropped), validation, and generation of sing-box/subscription output. Uses `jsonobj` (order-preserving JSON), `issue`, and `convert`.
- `convert`: Surge lines and mihomo proxy lists, produced by `sub-store-convert` (Sub-Store's conversion core in an embedded JS VM), pinned to the published release in `go.mod`. A converter that drops a proxy is an error, never a silent omission.
- `configs`: full client configs (Go `text/template` templates + slots wired on a second canvas, Surge validity checks). Independent of `graph`; only depends on `jsonobj` and `issue`.
- `deploy`: remote shell scripts as testable strings (preflight, upload, check, replace, health check, rollback, ufw). A leaf package that `graph` imports (not the reverse).
- `ops`: ssh execution, subscription fetch/cache, flows, job queue. `probe`: in-process connection tests using the embedded sing-box library (registers all 8 client protocols: trojan, hysteria2, anytls, snell, vless, vmess, shadowsocks, tuic; version pinned in `go.mod`).
- `store`: reads/writes `~/.config/proxygen` with permissions and revisions; `atomicfile`: temp-file + rename writes (mode 600).
- `bundle` (HKDF-SHA256 + AES-256-GCM encrypted distribution, >=16-char token file, HTTP handler returning 404 by default unless `-redirect` is set; served by the standalone `cmd/bundle-server` on the VPS) and `backup` (age encryption to SSH public keys).

Web (`web/src`): `app/` assembles pages; `features/{graph,configs,deploy}` own their state (zustand stores) and UI; `shared/` must not import from `features/`; `deploy` may depend on `graph`, but `graph` and `configs` must not depend on each other. Port/wire colors are defined in one place, `handleTone` in `features/graph/model/graph.ts` (node categories: `CATEGORY_OF` there, colors in `nodes/categories.ts`); tests verify edge-color rules, so change them together with the Go-side port rules (`internal/graph/ports.go`).

## Conventions that matter

- **Golden snapshots:** `internal/graph/testdata/*.{input,parsed,compile}.json` are generated from fixtures in `fixtures_test.go`. Graph file format, validation messages, and every generated file (including JSON key order) must stay byte-identical unless the change is intentional; then run `go test ./internal/graph -update` and review the diff.
- Client node names are fixed as `server-[exit-]protocol-port` and identical across sing-box/Clash/Surge.
- Deploy safety is intentional: nothing is touched if validation fails; ports are opened before apply and pruned only after the health check; failed health check auto-rolls back; ufw only removes rules tagged `proxy-graph` and never touches 22/80/443. Shell commands sent over ssh must keep escaping/validation of aliases, container names and paths.
- `proxygen configs` is all-or-nothing: if any config fails to render, no files are written. Generated files are written atomically with mode 600.
- Disabled servers are excluded from generation, deploy, subscriptions, exit-group membership and port-conflict checks.
- Tests for ssh/docker/ufw flows run the real remote scripts against fake `docker`/`ufw` shell scripts in `internal/ops/testdata/fakes/`; don't require real servers.
