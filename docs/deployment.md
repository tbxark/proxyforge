# Deployment

For each server that has an ssh alias and "Generate server config" on, these steps run in order, using only ssh:

1. **Preflight:** the container exists and the directory is writable. If any check fails, the server is not changed.
2. **ufw: open new ports first** (see [Firewall (ufw)](#firewall-ufw)).
3. Upload to `<path>.new` -> run `sing-box check` using the same image as the running container -> back up to `<path>.bak` and replace (permissions preserved) -> `docker restart <container>` -> **health check** (running and not restarting again) -> if unhealthy, **automatically roll back**.
4. **ufw: after health is confirmed, delete ports that are no longer needed** (during rollback, the old ports are still open).
5. When everything is done, run a connection test over **nodes published to subscriptions** on those servers using the embedded sing-box.

`proxygen deploy` prints the plan and asks for confirmation. `--dry-run` only prints (it also reads ufw's pending changes without modifying anything). Use `--yes` in non-interactive environments. If validation fails, no server is touched.

If the ssh user is not root (a Google Cloud login, for example), turn on **Run commands with sudo** on the server node (`"sudo": true` in `graph.json`). Every remote command (docker, ufw, writing the config) then runs through sudo.

- **Passwordless sudo** (Google Cloud OS Login with `roles/compute.osAdminLogin`, or the `google-sudoers` group): nothing more to do. Without a password, sudo runs as `sudo -n`, which never asks; if it would need one, the job stops with an error that says so.
- **sudo asks for a password**: the Deploy panel shows a **sudo password** field when a server has sudo on, and the CLI (`deploy`, `rollback`, `firewall`, `doctor --remote`, `status`) prompts for it without echo. The password is never saved: the web UI keeps it in page state and sends it with the job request; the CLI keeps it in memory. It is not part of job events or logs. On the server it travels over the ssh connection's stdin (never on a command line, so it does not show in `ps`) and is handed to `sudo -S` only if sudo actually asks. Leave it empty for passwordless sudo.

Defaults: container `sing-box`, config `/etc/sing-box/config.json` (changeable under Advanced on the server node). The container must mount the config directory at the **same path**. sing-box on the server must be >= 1.14.0 (for the snell inbound).

**If a deploy is interrupted** (Ctrl-C, killed background process, network drop), the local ssh session ends and the remote may be partway through: `<path>.new` may remain, or the config may be replaced but not yet restarted. Any of these states can be fixed by running `proxygen deploy` again (the upload overwrites `.new`, and a failed health check still rolls back automatically), or by running `proxygen rollback` to restore `.bak`. Jobs started from the web behave the same way: if the background process exits, it is interrupted, and you handle it the same way after restarting.

## Deploying from the web

The "Deploy" tab in the top bar opens the deploy page in the side panel. **You don't have to deploy all servers at once.**

1. **Each server has its own row and buttons:** "Preview", "Deploy", "Firewall", and "Rollback" (inline icons). Clicking a row only affects that server. Each row shows the `port/protocol` it will open, and clicking the name locates it on the canvas.
2. To act on several servers, check their boxes; "Preview selected / Deploy selected / Firewall selected / Rollback selected" appear below. By default **none are selected**, so other servers are never touched by mistake.
3. **Preview (read-only):** reads the current server config and compares it line by line with the config to be deployed (changes expand as a diff: removed lines in red, added in green). It also lists the ufw ports to add or remove. A first deploy notes that no config exists on the server yet. The CLI equivalent is `proxygen deploy --dry-run`.
4. **Deploy / Firewall / Rollback** first show a confirmation that states what will happen on which servers (Deploy and Firewall dialogs also offer a dry-run preview first). Then **live progress** shows each server's steps: preflight, opening ports, upload, config check, apply and restart, health check, and port cleanup. Failed steps expand automatically with the reason. The connection test results appear at the end.
5. **Options** (collapsed by default; summary shown in the title): sync firewall (on by default), prune unmanaged ufw rules (off by default; use with care), test connections after deploy (on by default).
6. **Starting from the canvas:** the server node's "Deploy this server..." or right-click server -> "Deploy this server..." / "Sync firewall...". This opens the panel targeting only that server, with a confirmation.
7. Servers without an ssh alias only generate configs. They are listed under "Generate only, cannot deploy here". If there are errors, the top of the panel explains and offers a one-click jump to "Issues".

- Deploys use the **graph file on disk**, so a deploy can start only after the save completes (the top bar shows "Saved") and the graph has no errors.
- Only one job runs at a time. After a page refresh, the UI reattaches to the running (or most recent) job, so progress is not lost.
- Jobs run in the Go backend using your local ssh config (aliases, keys, and jump hosts work as usual). The web UI only starts and displays jobs. The backend listens only on 127.0.0.1 by default and accepts only same-origin requests, so other web pages or outside processes cannot trigger a deploy.

## Firewall (ufw)

- 22/80/443 are always allowed. The tool **never adds or removes** them.
- Other ports come from the graph: any port needed is opened (`8300/tcp`, `8600/udp`, ...), and any no longer needed is removed.
- Rules the tool adds carry the comment `proxy-graph`. It **only removes rules it added**; manual rules are left alone.
  To also remove existing non-tool single-port rules on a server (for example, after migrating from an old config), add `--prune-unmanaged`. Port ranges and 22/80/443 are still left alone. Preview first with `proxygen deploy --dry-run --prune-unmanaged`.
- If ufw is not installed or not enabled, the step is skipped automatically. `--no-firewall` disables it entirely. `proxygen firewall` syncs only the firewall.

## Connection tests

`proxygen test` (or automatically after a deploy) creates an outbound for each **subscription-published node** (excluding local `socks`/`mixed` inbounds and proxies with "Publish to subscription" turned off) using the embedded sing-box library (no local sing-box install needed). Each node's connection routes only to that node (everything else is rejected, so nothing can "succeed" by connecting directly). It then requests `https://www.gstatic.com/generate_204` through each node. `--node` tests only some nodes, `--url` changes the test URL, and `--timeout` sets the timeout in seconds. If any node fails, the exit code is non-zero.

Failed nodes report the cause directly (for example `quic: transport closed: connection refused`; for timeouts, whether it stalled at connecting to the node, the TLS handshake, or waiting for a response) and show sing-box's log for that node. `--verbose` (`-v`) shows timing for every node (connect / TLS handshake / first byte) and the logs. The embedded sing-box version is pinned in `go.mod` and registers the protocols a subscription can publish (trojan, hysteria2, anytls, snell, vless, vmess, shadowsocks, tuic), so the probe does not depend on whichever sing-box the server container runs. **The probe never verifies server certificates**, so a self-signed one does not make a test fail; it checks that the node answers, not that the certificate is trusted. The nodes in subscriptions keep their own `skipVerify` setting, so real clients still verify unless you turned that on.
