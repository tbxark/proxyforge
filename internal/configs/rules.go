package configs

import (
	"errors"
	"fmt"
	neturl "net/url"
	"path"
	"slices"
	"strings"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// The rules are written once, as a Surge rule list; Clash and sing-box get them as remote rule sets, which their
// hosts serve in each client's own format next to the Surge lists (overridable per Rules node or in configs.json).

var (
	defaultClashRewrites = []URLRewrite{
		{From: "/Surge/", To: "/Clash/"},
		{From: ".list", To: ".yaml"},
	}
	defaultSingboxRewrites = []URLRewrite{
		{From: "/Surge/", To: "/SingBox/"},
		{From: ".list", To: ".srs"},
	}
)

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

// DomainSets returns unique Surge DOMAIN-SET URLs in rule order, optionally filtered by
// policy. A [Host] template can reuse the rule list for split DNS.
func (r *RulesValue) DomainSets(policies ...string) []string {
	var urls []string
	seen := make(map[string]bool)
	for raw := range strings.SplitSeq(r.Surge, "\n") {
		fields := surgeFields(strings.TrimSpace(raw))
		if len(fields) < 3 || strings.TrimSpace(fields[0]) != "DOMAIN-SET" {
			continue
		}
		url, policy := strings.TrimSpace(fields[1]), strings.TrimSpace(fields[2])
		if url != "" && !seen[url] && (len(policies) == 0 || slices.Contains(policies, policy)) {
			urls = append(urls, url)
			seen[url] = true
		}
	}
	return urls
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

// uniqueName is the provider name for a file path: its base name without the extension, with `_2`, `_3` ... for repeats.
func uniqueName(counts map[string]int, urlPath, ext string) string {
	name := strings.TrimSuffix(path.Base(urlPath), ext)
	counts[name]++
	if counts[name] > 1 {
		name = fmt.Sprintf("%s_%d", name, counts[name])
	}
	return name
}

func applyRewrites(u *neturl.URL, rules []URLRewrite) (neturl.URL, error) {
	rewritten := *u
	hostPath := rewritten.Host + rewritten.Path
	for _, r := range rules {
		if r.From == "" {
			return neturl.URL{}, errors.New(`rule-set URL rewrite "from" cannot be empty`)
		}
		hostPath = strings.Replace(hostPath, r.From, r.To, 1)
	}
	if host, p, ok := strings.Cut(hostPath, "/"); ok {
		rewritten.Host = host
		rewritten.Path = "/" + p
	} else {
		rewritten.Host = hostPath
		rewritten.Path = ""
	}
	rewritten.RawPath = ""
	if rewritten.Host == "" {
		return neturl.URL{}, fmt.Errorf("URL rewrite left empty host for %q", u.String())
	}
	return rewritten, nil
}

func newRulesValue(format, surge string, opts RulesOptions) (*RulesValue, error) {
	clashRules := opts.ClashRewrites
	if clashRules == nil {
		clashRules = defaultClashRewrites
	}
	sbRules := opts.SingboxRewrites
	if sbRules == nil {
		sbRules = defaultSingboxRewrites
	}
	rules := &RulesValue{Surge: surge, SingboxRules: []any{}, SingboxRuleSet: []any{}}
	clashCounts, singboxCounts := map[string]int{}, map[string]int{}
	var providers, items []string
	for _, line := range parseRuleSetLines(surge) {
		// These built-ins stay in .Surge. Other clients still require URLs for conversion.
		if format == FormatSurge && !line.domainSet && (line.url == "LAN" || line.url == "SYSTEM") {
			continue
		}
		parsed, err := neturl.Parse(line.url)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("%q is not a URL", line.url)
		}

		clashURL, err := applyRewrites(parsed, clashRules)
		if err != nil {
			return nil, err
		}
		name := uniqueName(clashCounts, clashURL.Path, ".yaml")
		behavior := "classical"
		if line.domainSet {
			behavior = "domain"
		}
		providers = append(providers, fmt.Sprintf("  %s:\n    type: http\n    url: %s\n    interval: 600\n    behavior: %s\n    format: yaml\n    size-limit: 0", name, jsonobj.Quote(clashURL.String()), behavior))
		items = append(items, fmt.Sprintf("  - RULE-SET,%s,%s", name, line.policy))

		sbURL, err := applyRewrites(parsed, sbRules)
		if err != nil {
			return nil, err
		}
		name = uniqueName(singboxCounts, sbURL.Path, ".srs")
		rules.SingboxRules = append(rules.SingboxRules, jsonobj.O("rule_set", name, "outbound", line.policy))
		ruleSet := jsonobj.O("tag", name, "type", "remote", "format", "binary", "url", sbURL.String())
		if opts.DownloadDetour != "" {
			ruleSet = ruleSet.Set("download_detour", opts.DownloadDetour)
		}
		rules.SingboxRuleSet = append(rules.SingboxRuleSet, ruleSet)
	}
	rules.Clash = "rule-providers:\n" + strings.Join(providers, "\n") + "\n\nrules:\n" + strings.Join(items, "\n")
	return rules, nil
}
