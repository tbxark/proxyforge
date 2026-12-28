# Backup (encrypted with an SSH public key)

Back up the config that cannot be regenerated (`graph.json`, `configs.json`, `key.json`, `bundle.json`) into **one file**, encrypted with your SSH public key (for example, the one you uploaded to GitHub). Backing up needs no passphrase, and the output can go anywhere (iCloud Drive, a private git repo, a USB drive). Only the matching **private** key can open it. It uses the [age](https://age-encryption.org) format, which is built in, so nothing extra needs installing.

```sh
proxygen backup init --recipient ~/.ssh/id_ed25519.pub --identity ~/.ssh/id_ed25519 --out ~/proxygen-backups/
proxygen backup                       # each time after: write a new encrypted backup
proxygen backup restore [--dry-run]   # new machine or after a disaster: open with the private key and restore
```

- [YAML and JSON](reference.md#configuration-files) can be mixed. Each backup stores the active file for each name with its original extension and contents. The local backup settings stay on this machine. Restore stops before writing if the archive contains multiple extensions for one name or the active local file uses a different extension.
- `init` writes `backup.json` (public key, private key file path, backup directory; none of these are secret). You can also pass `--recipient`, `--identity`, and `--out` on each run. `--recipient` can be the `ssh-ed25519 AAAA...` line or a path to a `.pub` file. ed25519 and rsa are supported.
- If `--out` is a directory (or ends with `/`), each run creates `proxygen-<time>.age`. If it's a file, each run overwrites it. Backups are ASCII text, so they work well in git. Missing files are skipped. `bundle.txt` and `out/` can always be regenerated, so they are not backed up.
- `restore` picks the newest backup in `--out` by default (or use `--from`). If the private key has a passphrase, it prompts in the terminal, so a terminal is required. After decrypting, **every file is validated first** (the graph, configs, tokens, and bundle settings must all be readable by this tool, and the backup must not contain other file names). If any check fails, **nothing** is written. Then it lists new / same / differs and writes only after confirmation (`--yes` skips). Identical content is left alone; replaced files keep a `<name>.bak`. Files are written atomically with mode 600.
- If the private key or its passphrase is lost, the backup cannot be opened. The private key itself is not backed up and is never modified by this tool.
