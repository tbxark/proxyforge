package deploy

import (
	"fmt"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// PreflightScript: the container must exist and the target directory must be writable before anything is uploaded.
func PreflightScript(t DeployTarget) string {
	dir := dirnameOf(t.RemotePath)
	return lines(
		"set -eu",
		fmt.Sprintf("status=$(docker inspect -f '{{.State.Status}}' %s)", Shq(t.Container)),
		fmt.Sprintf(`[ -w %s ] || { printf '%%s\n' %s >&2; exit 1; }`, Shq(dir), Shq("not writable: "+dir)),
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
		fmt.Sprintf("backup=%s", Shq(BackupPath(t.RemotePath))),
		fmt.Sprintf("if [ -f %s ]; then cp -p %s \"$backup\"; fi", current, current),
		fmt.Sprintf("mv -f %s %s", Shq(NewPath(t.RemotePath)), current),
		// A failed restart has already replaced the live file. Put the backup back before the script exits.
		fmt.Sprintf("docker restart %s >/dev/null || { if [ -f \"$backup\" ]; then cp -p \"$backup\" %s; docker restart %s >/dev/null || true; fi; exit 1; }", Shq(t.Container), current, Shq(t.Container)),
	)
}

// HealthScript: healthy means running, and not restarted again (crash loop) during the observation window.
func HealthScript(t DeployTarget, settleSeconds, observeSeconds float64) string {
	container := Shq(t.Container)
	return lines(
		"set -u",
		fmt.Sprintf("sleep %s", jsonobj.Number(settleSeconds)),
		fmt.Sprintf("status() { docker inspect -f '{{.State.Status}}' %s 2>/dev/null || echo missing; }", container),
		fmt.Sprintf("started() { docker inspect -f '{{.State.StartedAt}}' %s 2>/dev/null; }", container),
		"s1=$(status); t1=$(started)",
		fmt.Sprintf("sleep %s", jsonobj.Number(observeSeconds)),
		"s2=$(status); t2=$(started)",
		`if [ "$s1" = running ] && [ "$s2" = running ] && [ "$t1" = "$t2" ]; then echo running; exit 0; fi`,
		fmt.Sprintf(`printf 'container %%s is not healthy: %%s -> %%s\n' %s "$s1" "$s2" >&2`, container),
		fmt.Sprintf("docker logs --tail 30 %s >&2 || true", container),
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
		fmt.Sprintf(`[ -f %s ] || { printf '%%s\n' %s >&2; exit 1; }`, backup, Shq("no backup at "+BackupPath(t.RemotePath))),
		fmt.Sprintf("cp -p %s %s", backup, Shq(t.RemotePath)),
		fmt.Sprintf("docker restart %s >/dev/null", Shq(t.Container)),
	)
}

// PushFileScript reads a file from stdin and puts it at remotePath in one rename, readable by everyone (the text is
// encrypted, and the server that reads it runs as another user). The directory must already exist; the old file is
// never half-replaced.
func PushFileScript(remotePath string) string {
	dir := dirnameOf(remotePath)
	tmp := remotePath + ".tmp"
	return lines(
		"set -eu",
		"umask 022",
		fmt.Sprintf(`[ -d %s ] || { printf '%%s\n' %s >&2; exit 1; }`, Shq(dir), Shq("directory does not exist: "+dir)),
		fmt.Sprintf("trap 'rm -f %s' EXIT", Shq(tmp)),
		"cat > "+Shq(tmp),
		"chmod 0644 "+Shq(tmp),
		fmt.Sprintf("mv -f %s %s", Shq(tmp), Shq(remotePath)),
	)
}
