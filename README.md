# ProxyForge

Describe your proxies as a graph: proxy nodes, servers, and subscriptions connected by edges. One graph produces the **sing-box server configs** and the **client subscriptions** (sing-box, Clash, Surge), and also handles deployment over ssh, the firewall (ufw), and connection tests.

- **Go backend, web UI only renders.** The `proxygen` binary reads and writes local files, validates the graph, generates configs, deploys over ssh, runs probes, and serves an HTTP API. `web/` (Vite + React) draws the canvas and panels.
- **One binary.** The built web UI is embedded with `go:embed`, so `proxygen` is the whole tool.
- **CLI and web share one code path**, so deploying from the web does exactly what `proxygen deploy` does.
- **All data lives in `~/.config/proxygen/`** (override with `PROXYGEN_HOME`). Edit the graph by hand or on the web canvas. All five local configurations support [JSON and YAML](docs/reference.md#configuration-files).
- **Protocols:** trojan, hysteria2, anytls, snell, vless, vmess, shadowsocks, and tuic (sing-box >= 1.14), plus local SOCKS and mixed inbounds, WARP exit, and exit groups.

## Quick start

Install with Go 1.27 or newer. The Go binary directory (normally `~/go/bin`) must be on your `PATH`. The prebuilt web UI is included in the Go module, so Node.js and pnpm are not needed:

```sh
go install github.com/tbxark/proxyforge/cmd/proxygen@latest
proxygen
```

To try generation without a server, use the sample from a repository checkout in an isolated home:

```sh
mkdir -p /tmp/proxygen-demo
cp examples/starter.json /tmp/proxygen-demo/graph.json
PROXYGEN_HOME=/tmp/proxygen-demo proxygen generate
```

Inspect `/tmp/proxygen-demo/out/`, or run `PROXYGEN_HOME=/tmp/proxygen-demo proxygen` to explore the graph in the UI. The example uses a reserved IP, placeholder domain and password; it is not a working server configuration. Replace them with your own values before real use, and remove the demo directory when finished.

Run `proxygen doctor` to check the local graph, embedded UI, and SSH availability (`--remote --server NAME` also checks the server's Docker container and sing-box version). To deploy, configure an SSH alias and an existing remote Docker container first; see [Deployment](docs/deployment.md).

## Commands

| Command | Purpose |
|---|---|
| `proxygen` / `proxygen serve` | Start the backend and open the web UI |
| `proxygen generate` | Write server configs and client subscriptions |
| `proxygen configs` | Render full client configs from templates |
| `proxygen deploy` / `rollback` / `firewall` | Deploy, roll back, or sync ufw on servers |
| `proxygen test` | Probe each published node through the embedded sing-box |
| `proxygen bundle` / `backup` | Encrypted distribution and encrypted backups |
| `proxygen status` / `doctor` / `path` | Inspect state and environment |

## Documentation

| Topic | Page |
|---|---|
| Daily tasks (add a port, go live, roll back) | [docs/daily-tasks.md](docs/daily-tasks.md) |
| Graph model: wires, node types, deploy/exit sets, splits, exit groups | [docs/graph.md](docs/graph.md) |
| Canvas and side panel shortcuts | [docs/canvas.md](docs/canvas.md) |
| Full client configs (templates and slots) | [docs/configs.md](docs/configs.md) |
| Deployment, firewall, connection tests | [docs/deployment.md](docs/deployment.md) |
| Generated files and local output | [docs/output.md](docs/output.md) |
| Encrypted distribution (`bundle-server`) | [docs/bundle.md](docs/bundle.md) |
| Encrypted backups | [docs/backup.md](docs/backup.md) |
| Snell, web/file sync, notes | [docs/reference.md](docs/reference.md) |
| Security model | [docs/security.md](docs/security.md) |
| Development and code layout | [docs/development.md](docs/development.md) |

## Security

The graph and generated files contain plaintext passwords (mode 600); never commit them. The backend binds only to `127.0.0.1` and rejects unknown Hosts and cross-origin requests. See [docs/security.md](docs/security.md).

## License

**ProxyForge** is released under the MIT license. [See LICENSE](LICENSE) for details.
