# Full client configs

A subscription only contains nodes. A **full client config** (proxy groups, DNS, inbounds, rules) is produced by a **template** plus **wires** on a separate canvas. It is independent of the proxy graph. The web top bar switches between "Proxy nodes" and "Configs". Both data sets live in `~/.config/proxygen/configs.json`, which you can also edit by hand.

- **Templates** (open a config node by double-clicking it on the Configs page; changes save immediately). A template has a body (Go `text/template`) and named **slots**. Reference slots in the body with `{{ .Slots.<name> }}`. Each slot has a type and a **default**:
  - **Text**: a string, e.g. a per-platform Clash header or shared hosts.
  - **Rules**: a Surge-style rule list. Templates use `.Clash` (`rule-providers` and `rules`), `.Surge`, `.SingboxRules`, and `.SingboxRuleSet`. Under Advanced on a Rules node (or top-level `rules` in `configs.json`), set optional `downloadDetour` and URL rewrites (`clashRewrites`, `singboxRewrites`; by default `/Surge/` paths rewrite to `/Clash/` and `/SingBox/` while preserving query tokens).
  - **Subscription link**: has a format (sing-box, Clash, Surge, or Loon). Use `.URL`. For sing-box and Surge links, the Go side fetches the content and exposes `.Names` (node names), `.Outbounds` (sing-box), and `.Lines` / `.Text` (Surge `[Proxy]` lines). Node names can get a prefix and have emoji stripped. Clash and Loon links pass only the URL. The client fetches it.
  - Functions: `json`, `indent n`, `list`, `concat`, `join`. sing-box output is validated as JSON and re-indented. Surge output is checked for duplicate proxy or group names, empty groups, group members that don't exist, and rules that reference missing policies.
- **Configs canvas** (Configs page): add Subscription link, Rules, and Text nodes (name them and fill in content), then add a Config node. Pick a template and an output file name. Each template slot is an input port; connect nodes to them. Connections must match types (text to text slots, rules to rule slots, sing-box links to sing-box slots). **Unconnected slots use the template default.** One Clash template is enough for mac, win, and tproxy: the header is a text slot, and each config connects its own text node. Supports undo/redo (`Cmd/Ctrl+Z`, `Shift+Cmd/Ctrl+Z`), 20px grid snap, node duplication, and right-click context menus.
- Subscription content is cached in `~/.config/proxygen/cache/`. Web previews use the cache; "Refresh subscription" re-fetches. The CLI re-fetches by default; `--offline` uses only the cache.
- CLI: `proxygen configs [--only NAME,...] [--out DIR] [--offline] [--stdout]`. The default output is `~/.config/proxygen/out/configs`, changeable in the "Output" tab. If any config fails to render, **no files are written**.

## Loon

Use `format: loon` for the template and its Loon link slots. In `[Remote Proxy]`, write
`Provider = {{ .Slots.sub.URL }},enabled=true`. Use text slots for native `[Rule]` and
`[Remote Rule]` entries. Loon profiles render verbatim without Surge syntax checks.

## Surge for Mac

For policies supplied outside a Surge profile, list their exact names in the template's
**External policies** field (`externalPolicies: ["Remote A", "Remote B"]`). This allows
those references during validation without adding definitions to the file. Other
unresolved names, duplicate definitions and empty groups still fail validation.

To keep subscriptions in the profile, add a Surge link slot in the template editor and enable **URL only** (`"urlOnly": true`). Use `policy-path={{ .Slots.sub.URL }}` in a proxy group. Surge downloads the subscription on its own schedule. This slot needs no subscription cache, even for a first offline render. The same link can feed a second slot with **URL only** disabled to embed nodes using `{{ .Slots.sub.Text }}`. Prefix and emoji settings apply only to embedded nodes.

A rules slot preserves Surge's built-in LAN and SYSTEM sets in `{{ .Slots.rules.Surge }}`. In `[Host]`, use `{{ range .Slots.rules.DomainSets "Proxy" "Special" }}` to iterate over unique DOMAIN-SET URLs for those policies in rule order. Omit the policy names to include all domain sets.

Try the [sample canvas](../examples/surge-mac.json) from the repository root. It uses placeholder subscription and domain-set URLs. Replace both before loading the profile in Surge.

```sh
proxygen configs --configs examples/surge-mac.json --only surge-mac --offline --out ./out
surge-cli --check ./out/surge/Main.conf
```

For a canvas saved in `~/.config/proxygen/configs.json`, run `proxygen configs --only surge-mac --offline`. This writes the generated file locally. It does not activate a profile or update iCloud.
