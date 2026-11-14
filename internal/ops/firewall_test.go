package ops

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/tbxark/proxy/internal/deploy"
)

var wanted = []string{"8300/tcp", "8300/udp", "8400/tcp", "8600/udp"}

func plus(ports ...string) []string {
	out := make([]string, len(ports))
	for i, p := range ports {
		out[i] = "+ " + p
	}
	return out
}

func runFirewall(t *testing.T, h *fakeHost, ports []string, mode deploy.FirewallMode, unmanaged bool) FirewallChanges {
	t.Helper()
	changes, err := SyncFirewall(context.Background(), h.remote, ports, mode, unmanaged)
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func assertEqual(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %#v\nwant %#v", got, want)
	}
}

func TestFirewallOpensMissingPortsWithTheToolsComment(t *testing.T) {
	h := newFakeHost(t)
	got := runFirewall(t, h, append([]string{"443/tcp", "80/tcp"}, wanted...), deploy.FirewallAdd, false)
	assertEqual(t, got.Changes, plus(wanted...))
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|", "8300/tcp|proxy-graph", "8300/udp|proxy-graph", "8400/tcp|proxy-graph", "8600/udp|proxy-graph"})
}

func TestFirewallAddIsIdempotent(t *testing.T) {
	h := newFakeHost(t)
	runFirewall(t, h, wanted, deploy.FirewallAdd, false)
	again := runFirewall(t, h, wanted, deploy.FirewallAdd, false)
	assertEqual(t, again.Changes, []string(nil))
	if n := len(h.rules(t)); n != 3+len(wanted) {
		t.Errorf("rules = %d", n)
	}
}

func TestFirewallPruneRemovesOnlyTaggedRulesNoLongerWanted(t *testing.T) {
	h := newFakeHost(t)
	runFirewall(t, h, wanted, deploy.FirewallAdd, false)
	h.setRules(t, append(h.rules(t), "465/tcp|", "51820/udp|")...) // hand-made rules for other services
	got := runFirewall(t, h, []string{"8300/tcp", "8300/udp"}, deploy.FirewallPrune, false)
	assertEqual(t, got.Changes, []string{"- 8400/tcp", "- 8600/udp"})
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|", "8300/tcp|proxy-graph", "8300/udp|proxy-graph", "465/tcp|", "51820/udp|"})
}

func TestFirewallPruneUnmanagedKeepsDefaultsRangesAndWantedPorts(t *testing.T) {
	h := newFakeHost(t)
	h.setRules(t, "22/tcp|", "80|", "443|", "465/tcp|", "987|", "8000:9000/tcp|", "8300/tcp|")
	got := runFirewall(t, h, []string{"8300/tcp", "8300/udp"}, deploy.FirewallPrune, true)
	sort.Strings(got.Changes)
	assertEqual(t, got.Changes, []string{"- 465/tcp", "- 987"})
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|", "8000:9000/tcp|", "8300/tcp|"})
}

func TestFirewallDoesNotDuplicateWhenAnUntaggedRuleAlreadyOpensThePort(t *testing.T) {
	h := newFakeHost(t)
	h.setRules(t, "22/tcp|", "80|", "443|", "8300|", "8400/tcp|")
	got := runFirewall(t, h, wanted, deploy.FirewallAdd, false)
	assertEqual(t, got.Changes, []string{"+ 8600/udp"}) // 8300 (any protocol) and 8400/tcp are already open
}

func TestFirewallPlanReportsWithoutChanging(t *testing.T) {
	h := newFakeHost(t)
	runFirewall(t, h, []string{"8300/tcp", "8400/tcp"}, deploy.FirewallAdd, false)
	before := h.rules(t)
	plan := runFirewall(t, h, []string{"8300/tcp", "8600/udp"}, deploy.FirewallPlan, false)
	assertEqual(t, plan.Changes, []string{"+ 8600/udp", "- 8400/tcp"})
	assertEqual(t, h.rules(t), before)
}

func TestFirewallSkipsQuietlyWhenUfwIsInactiveOrMissing(t *testing.T) {
	h := newFakeHost(t)
	writeFile(t, filepath.Join(h.ufw, "inactive"), "")
	inactive := runFirewall(t, h, wanted, deploy.FirewallAdd, false)
	assertEqual(t, inactive, FirewallChanges{Notes: []string{"skip: ufw is not active"}})
	assertEqual(t, h.rules(t), []string{"22/tcp|", "80|", "443|"})

	none := Local(append(os.Environ(), "PATH=/usr/bin:/bin")) // no ufw on this PATH
	missing, err := SyncFirewall(context.Background(), none, wanted, deploy.FirewallAdd, false)
	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, missing.Notes, []string{"skip: ufw is not installed"})
}
