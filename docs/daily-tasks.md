# Daily tasks

| Task | How |
|---|---|
| Add a port | In JSON, change `"ports": "8400"` to `"8400, 9400"`, or edit it on the node |
| Change a password | Edit the `password` on the proxy node |
| Add a server | Copy a server node, change its name, domain, and ssh alias, then connect proxies to it |
| View the generated output | Web "Output" tab (the "Write all" button writes every file to one directory; an empty directory means `~/.config/proxygen/out/`, and the browser remembers it), or `proxygen generate` (writes to `~/.config/proxygen/out/`; `--out` picks another directory) |
| Go live | Web "Deploy", or `proxygen deploy --server SG` (omit `--server` for all) |
| Sync firewall | Web "Deploy -> Firewall", or `proxygen firewall --server SG` (omit `--server` for all; supports `--dry-run`) |
| Roll back | Web "Deploy -> Rollback", or `proxygen rollback --server SG` |
