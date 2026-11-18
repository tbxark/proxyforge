package deploy

import (
	"fmt"
	"strings"
)

// FirewallTag is the comment of every rule this tool adds, so it only ever removes what it created.
const FirewallTag = "proxy-graph"

// FirewallBasePorts are open by default and never added or removed by the tool.
var FirewallBasePorts = []int{22, 80, 443}

type FirewallMode string

const (
	FirewallPlan  FirewallMode = "plan"
	FirewallAdd   FirewallMode = "add"
	FirewallPrune FirewallMode = "prune"
)

// FirewallScript keeps ufw in step with `ports` (`8300/tcp`, `8600/udp`, ...). 22/80/443 are never touched.
//   - add:   allow every missing port (run before the new config starts, so clients can connect at once)
//   - prune: delete tagged rules that are no longer wanted (run after the new config is healthy); with
//     includeUnmanaged, also delete other single-port rules, which is how a server migrated from hand-managed rules is cleaned up
//   - plan:  print what add + prune would do
//
// Output lines are `+ 8300/tcp`, `- 465/tcp` or `skip: <reason>`. Missing or inactive ufw is a skip, not an error.
func FirewallScript(ports []string, mode FirewallMode, includeUnmanaged bool) string {
	prune := "0"
	if includeUnmanaged {
		prune = "1"
	}
	base := make([]string, len(FirewallBasePorts))
	for i, p := range FirewallBasePorts {
		base[i] = fmt.Sprint(p)
	}
	return lines(
		"set -u",
		"TAG="+Shq(FirewallTag),
		"DESIRED="+Shq(strings.Join(ports, " ")),
		"MODE="+string(mode),
		"PRUNE_OTHER="+prune,
		"BASE="+Shq(strings.Join(base, " ")),
		`command -v ufw >/dev/null 2>&1 || { echo "skip: ufw is not installed"; exit 0; }`,
		`STATUS=$(ufw status 2>&1) || { echo "skip: cannot read ufw status"; exit 0; }`,
		`echo "$STATUS" | head -1 | grep -qi "^Status: active" || { echo "skip: ufw is not active"; exit 0; }`,
		`RULES=$(echo "$STATUS" | grep -v "(v6)" | grep " ALLOW " | grep -Ev " ALLOW (OUT|FWD) ")`,
		`MANAGED=$(echo "$RULES" | grep "# $TAG\$" | awk '{print $1}' | sort -u)`,
		`OTHER=$(echo "$RULES" | grep -v "# $TAG\$" | awk '{print $1}' | sort -u)`,
		`has() { echo "$1" | grep -qx -- "$2"; }`,
		`in_list() { for x in $1; do [ "$x" = "$2" ] && return 0; done; return 1; }`,
		`port_of() { echo "${1%%/*}"; }`,
		`is_base() { in_list "$BASE" "$(port_of "$1")"; }`,
		// ---- add
		`if [ "$MODE" != prune ]; then`,
		`  for d in $DESIRED; do`,
		`    is_base "$d" && continue`,
		`    has "$MANAGED" "$d" && continue`,
		`    # an untagged rule for the same port (with or without a protocol) already opens it`,
		`    has "$OTHER" "$d" && continue`,
		`    has "$OTHER" "$(port_of "$d")" && continue`,
		`    if [ "$MODE" = plan ]; then echo "+ $d"; else ufw allow "$d" comment "$TAG" >/dev/null 2>&1 && echo "+ $d" || echo "! failed to allow $d"; fi`,
		`  done`,
		`fi`,
		// ---- prune
		`if [ "$MODE" != add ]; then`,
		`  for m in $MANAGED; do`,
		`    is_base "$m" && continue`,
		`    in_list "$DESIRED" "$m" && continue`,
		`    if [ "$MODE" = plan ]; then echo "- $m"; else ufw delete allow "$m" >/dev/null 2>&1 && echo "- $m" || echo "! failed to remove $m"; fi`,
		`  done`,
		`  if [ "$PRUNE_OTHER" = 1 ]; then`,
		`    for o in $OTHER; do`,
		`      is_base "$o" && continue`,
		`      case "$o" in *:*) continue ;; esac   # port ranges are left alone`,
		`      in_list "$DESIRED" "$o" && continue`,
		`      in_list "$DESIRED" "$(port_of "$o")/tcp" && continue`,
		`      in_list "$DESIRED" "$(port_of "$o")/udp" && continue`,
		`      if [ "$MODE" = plan ]; then echo "- $o (not created by this tool)"; else ufw delete allow "$o" >/dev/null 2>&1 && echo "- $o" || echo "! failed to remove $o"; fi`,
		`    done`,
		`  fi`,
		`fi`,
		"exit 0",
	)
}
