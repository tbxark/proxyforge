package core

import (
	"fmt"
	"strings"
)

// Remote shell scripts for deploying a config file to a Docker host. They are plain strings so they can be unit-tested,
// printed by a dry run, and executed over ssh (or locally in tests) with the same semantics.

// DeployTarget is one file to put on a server and the container to restart for it.
type DeployTarget struct {
	Label      string `json:"label"`
	RemotePath string `json:"remotePath"`
	Container  string `json:"container"`
	Content    string `json:"content"`
	// Check runs `sing-box check` (inside an image of the running container) on the uploaded file before applying it.
	Check bool `json:"check"`
	// Version is the command that prints the version of the program in the container, e.g. `sing-box version`.
	Version string `json:"version,omitempty"`
}

// Shq is POSIX single-quote escaping.
func Shq(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func NewPath(remotePath string) string    { return remotePath + ".new" }
func BackupPath(remotePath string) string { return remotePath + ".bak" }

func dirnameOf(path string) string {
	i := strings.LastIndex(path, "/")
	if i < 1 {
		return "/"
	}
	return path[:i]
}

func lines(l ...string) string { return strings.Join(l, "\n") }

// PreflightScript: the container must exist and the target directory must be writable before anything is uploaded.
func PreflightScript(t DeployTarget) string {
	dir := dirnameOf(t.RemotePath)
	return lines(
		"set -eu",
		fmt.Sprintf("status=$(docker inspect -f '{{.State.Status}}' %s)", Shq(t.Container)),
		fmt.Sprintf(`[ -w %s ] || { echo "not writable: %s" >&2; exit 1; }`, Shq(dir), dir),
		`echo "container $status"`,
	)
}

// UploadScript reads the new content from stdin; it never touches the live file.
func UploadScript(t DeployTarget) string {
	current, next := Shq(t.RemotePath), Shq(NewPath(t.RemotePath))
	return lines(
		"set -eu",
		"umask 077",
		"cat > "+next,
		fmt.Sprintf("if [ -f %s ]; then chmod --reference=%s %s 2>/dev/null || true; fi", current, current, next),
	)
}

// ReadScript prints the live file; it exits 3 when there is none yet (a first deployment).
func ReadScript(t DeployTarget) string {
	path := Shq(t.RemotePath)
	return lines("set -u", fmt.Sprintf("[ -f %s ] || exit 3", path), "cat "+path)
}

func CheckScript(t DeployTarget) string {
	dir := Shq(dirnameOf(t.RemotePath))
	return lines(
		"set -eu",
		fmt.Sprintf("image=$(docker inspect -f '{{.Image}}' %s)", Shq(t.Container)),
		fmt.Sprintf(`docker run --rm -v %s:%s:ro "$image" check -c %s`, dir, dir, Shq(NewPath(t.RemotePath))),
	)
}

func SwapScript(t DeployTarget) string {
	current := Shq(t.RemotePath)
	return lines(
		"set -eu",
		fmt.Sprintf("if [ -f %s ]; then cp -p %s %s; fi", current, current, Shq(BackupPath(t.RemotePath))),
		fmt.Sprintf("mv -f %s %s", Shq(NewPath(t.RemotePath)), current),
		fmt.Sprintf("docker restart %s >/dev/null", Shq(t.Container)),
	)
}

// HealthScript: healthy means running, and not restarted again (crash loop) during the observation window.
func HealthScript(t DeployTarget, settleSeconds, observeSeconds float64) string {
	container := Shq(t.Container)
	return lines(
		"set -u",
		fmt.Sprintf("sleep %s", jsNumber(settleSeconds)),
		fmt.Sprintf("status() { docker inspect -f '{{.State.Status}}' %s 2>/dev/null || echo missing; }", container),
		fmt.Sprintf("started() { docker inspect -f '{{.State.StartedAt}}' %s 2>/dev/null; }", container),
		"s1=$(status); t1=$(started)",
		fmt.Sprintf("sleep %s", jsNumber(observeSeconds)),
		"s2=$(status); t2=$(started)",
		`if [ "$s1" = running ] && [ "$s2" = running ] && [ "$t1" = "$t2" ]; then echo running; exit 0; fi`,
		fmt.Sprintf(`echo "container %s is not healthy: $s1 -> $s2" >&2`, t.Container),
		fmt.Sprintf("docker logs --tail 30 %s >&2 2>&1 || true", container),
		"exit 1",
	)
}

// VersionScript prints the first line of the version command run inside the running container, so it reports the
// binary that is actually serving, not whatever the image happens to be.
func VersionScript(t DeployTarget) string {
	return lines(
		"set -u",
		fmt.Sprintf(`out=$(docker exec %s %s 2>&1) || { echo "$out" >&2; exit 1; }`, Shq(t.Container), t.Version),
		`printf '%s\n' "$out" | head -n 1`,
	)
}

func RollbackScript(t DeployTarget) string {
	backup := Shq(BackupPath(t.RemotePath))
	return lines(
		"set -eu",
		fmt.Sprintf(`[ -f %s ] || { echo "no backup at %s" >&2; exit 1; }`, backup, BackupPath(t.RemotePath)),
		fmt.Sprintf("cp -p %s %s", backup, Shq(t.RemotePath)),
		fmt.Sprintf("docker restart %s >/dev/null", Shq(t.Container)),
	)
}

// ---- firewall (ufw)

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
		`RULES=$(echo "$STATUS" | grep -v "(v6)" | grep " ALLOW ")`,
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
