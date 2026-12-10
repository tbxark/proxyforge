# Security

- Config lives in `~/.config/proxygen/` (directory 700; graph file and `generate` output 600). The repo's `data/`, `*.graph.json`, and `out/` are in `.gitignore`. Do not commit them.
- Deploys run only over ssh. ssh aliases and container names are validated (for example, they may not start with `-`), and paths in remote commands are escaped.
- ufw only adds or removes rules tagged `proxy-graph` (unless `--prune-unmanaged` is given), and never touches 22/80/443.
- The web UI can trigger deploys, because the backend runs on your machine. So the backend binds only to 127.0.0.1 and rejects unknown Hosts and cross-origin requests. Deploys require a second confirmation in the web UI, and only one job may run at a time.
