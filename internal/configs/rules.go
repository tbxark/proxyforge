package configs

import (
	"fmt"
	"path"
	"strings"

	"github.com/tbxark/proxy/internal/jsonobj"
)

// The rules are written once, as a Surge rule list; Clash and sing-box get them as remote rule sets, which their
// hosts serve in each client's own format next to the Surge lists.

// singboxURLRewrites turn a Surge list URL into the matching sing-box rule-set URL, each applied once, in order.
var singboxURLRewrites = [][2]string{
	{"fuxxofruler.tbxark.com/Surge/", "fuxxofruler-sb.tbxark.com/"},
	{"fuxxmyruler.tbxark.com/proxy/Surge", "fuxxmyruler.tbxark.com/proxy/SingBox"},
	{".list", ".srs"},
	{"_Domain", ""},
	{"_Resolve", ""},
}

// RulesValue is a rule list in the shape of each client. Templates reach it as the value of a rules slot.
type RulesValue struct {
	// Surge is the rule list as written.
	Surge string
	// Clash is a `rule-providers:` block, a blank line, then `rules:` with its list items at indent 2.
	Clash string
	// SingboxRules and SingboxRuleSet are the entries to append to route.rules and route.rule_set.
	SingboxRules   []any
	SingboxRuleSet []any
}

// ruleSetLine is one RULE-SET / DOMAIN-SET line of the Surge list.
type ruleSetLine struct {
	domainSet bool
	url       string
	policy    string
}

func parseRuleSetLines(text string) []ruleSetLine {
	var lines []ruleSetLine
	for raw := range strings.SplitSeq(text, "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		parts := strings.Split(raw, ",")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) < 3 || (parts[0] != "RULE-SET" && parts[0] != "DOMAIN-SET") {
			continue
		}
		lines = append(lines, ruleSetLine{domainSet: parts[0] == "DOMAIN-SET", url: parts[1], policy: parts[2]})
	}
	return lines
}

// uniqueName is the provider name for a file: its base name without the extension, with `_2`, `_3` ... for repeats.
func uniqueName(counts map[string]int, url, ext string) string {
	name := strings.Replace(path.Base(url), ext, "", 1)
	counts[name]++
	if counts[name] > 1 {
		name = fmt.Sprintf("%s_%d", name, counts[name])
	}
	return name
}

func newRulesValue(surge string) (*RulesValue, error) {
	rules := &RulesValue{Surge: surge, SingboxRules: []any{}, SingboxRuleSet: []any{}}
	clashCounts, singboxCounts := map[string]int{}, map[string]int{}
	var providers, items []string
	for _, line := range parseRuleSetLines(surge) {
		if !strings.HasPrefix(line.url, "http") {
			return nil, fmt.Errorf("%q is not a URL", line.url)
		}

		url := strings.Replace(line.url, "/Surge/", "/Clash/", 1)
		url = strings.Replace(url, ".list", ".yaml", 1)
		name := uniqueName(clashCounts, url, ".yaml")
		behavior := "classical"
		if line.domainSet {
			behavior = "domain"
		}
		providers = append(providers, fmt.Sprintf("  %s:\n    type: http\n    url: %s\n    interval: 600\n    behavior: %s\n    format: yaml\n    size-limit: 0", name, jsonobj.Quote(url), behavior))
		items = append(items, fmt.Sprintf("  - RULE-SET,%s,%s", name, line.policy))

		url = line.url
		for _, r := range singboxURLRewrites {
			url = strings.Replace(url, r[0], r[1], 1)
		}
		name = uniqueName(singboxCounts, url, ".srs")
		rules.SingboxRules = append(rules.SingboxRules, jsonobj.O("rule_set", name, "outbound", line.policy))
		rules.SingboxRuleSet = append(rules.SingboxRuleSet, jsonobj.O("tag", name, "type", "remote", "format", "binary", "url", url, "download_detour", "Proxy"))
	}
	rules.Clash = "rule-providers:\n" + strings.Join(providers, "\n") + "\n\nrules:\n" + strings.Join(items, "\n")
	return rules, nil
}
