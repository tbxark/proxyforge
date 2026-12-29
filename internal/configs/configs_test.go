package configs

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/issue"
)

const testRules = `# > China
RULE-SET,https://rules.example.com/proxy/Surge/Direct.list,China
DOMAIN-SET,https://rules.example.com/Surge/China/China_Domain.list,China
RULE-SET,https://rules.example.com/Surge/Google/Google.list,Proxy,extended-matching
RULE-SET,https://rules.example.com/Surge/Google/Google.list,Final
`

const airport = `{"outbounds": [
  {"type": "trojan", "tag": "🇭🇰 香港 01", "server": "a.example.com", "server_port": 443},
  {"type": "trojan", "tag": "剩余流量：84GB", "server": "b.example.com", "server_port": 443}
]}`

const selfHost = `{"outbounds": [{"type": "snell", "tag": "Snell-SG", "server": "sg.example.com", "server_port": 8500}]}`

// cfgBuilder writes down a canvas the way the UI does.
type cfgBuilder struct {
	set  *ConfigSet
	next int
}

func newCfg() *cfgBuilder { return &cfgBuilder{set: EmptyConfigs()} }

func (b *cfgBuilder) tpl(name, format, body string, slots ...Slot) *cfgBuilder {
	b.set.Templates = append(b.set.Templates, &Template{Name: name, Format: format, Body: body, Slots: slots})
	return b
}

func (b *cfgBuilder) node(kind ConfigKind, data any) string {
	b.next++
	id := string(kind) + "-" + string(rune('a'+b.next))
	b.set.Nodes = append(b.set.Nodes, &ConfigNode{ID: id, Type: kind, Data: data})
	return id
}

func (b *cfgBuilder) wire(from, to, slot string) *cfgBuilder {
	b.next++
	b.set.Edges = append(b.set.Edges, Edge{ID: "e" + string(rune('a'+b.next)), Source: from, SourceHandle: "out", Target: to, TargetHandle: slot})
	return b
}

func (b *cfgBuilder) render(fetched map[string]Fetched, only ...string) (*ConfigPlan, *ConfigsResult) {
	plan := PlanConfigs(b.set, only)
	return plan, plan.Render(fetched)
}

func body(url, text string) map[string]Fetched {
	return map[string]Fetched{url: {URL: url, Body: []byte(text)}}
}

func TestClashConfigWiresHeaderAndRulesAndKeepsDefaults(t *testing.T) {
	b := newCfg().tpl("clash", FormatClash, `{{ .Slots.header }}
{{ .Slots.share }}
proxy-providers:
  subscribe:
    url: {{ .Slots.subscriber.URL }}
{{ .Slots.rules.Clash }}
  - MATCH,Final
`,
		Slot{Name: "header", Kind: SlotText, Default: "mode: rule"},
		Slot{Name: "share", Kind: SlotText, Default: "hosts:\n  a.lan: 10.0.0.1"},
		Slot{Name: "subscriber", Kind: SlotLink, Format: FormatClash, Default: "https://example.com/default"},
		Slot{Name: "rules", Kind: SlotRules})
	mac := b.node(ConfigText, &TextData{Name: "mac", Text: "mixed-port: 7890"})
	rules := b.node(ConfigRules, &RulesData{Name: "rules", Text: testRules})
	link := b.node(ConfigLink, &LinkData{Name: "airport", URL: "https://example.com/airport", Format: FormatClash})
	cfg := b.node(ConfigConfig, &ConfigData{Name: "clash-mac", Template: "clash", Out: "clash/config.mac.yaml"})
	b.wire(mac, cfg, "header").wire(rules, cfg, "rules").wire(link, cfg, "subscriber")

	plan, result := b.render(nil)
	if len(plan.URLs) != 0 {
		t.Fatalf("a clash link is only an address; nothing to fetch: %v", plan.URLs)
	}
	if result.HasErrors() {
		t.Fatalf("%+v", result)
	}
	out := result.Outputs[0]
	if out.Name != "clash-mac" || out.Path != "clash/config.mac.yaml" {
		t.Errorf("out = %+v", out)
	}
	want := `mixed-port: 7890
hosts:
  a.lan: 10.0.0.1
proxy-providers:
  subscribe:
    url: https://example.com/airport
rule-providers:
  Direct:
    type: http
    url: "https://rules.example.com/proxy/Clash/Direct.yaml"
    interval: 600
    behavior: classical
    format: yaml
    size-limit: 0
  China_Domain:
    type: http
    url: "https://rules.example.com/Clash/China/China_Domain.yaml"
    interval: 600
    behavior: domain
    format: yaml
    size-limit: 0
  Google:
    type: http
    url: "https://rules.example.com/Clash/Google/Google.yaml"
    interval: 600
    behavior: classical
    format: yaml
    size-limit: 0
  Google_2:
    type: http
    url: "https://rules.example.com/Clash/Google/Google.yaml"
    interval: 600
    behavior: classical
    format: yaml
    size-limit: 0

rules:
  - RULE-SET,Direct,China
  - RULE-SET,China_Domain,China
  - RULE-SET,Google,Proxy
  - RULE-SET,Google_2,Final
  - MATCH,Final
`
	if out.Content != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.Content, want)
	}
}

func TestSingboxConfigFetchesLinksAndRewritesNames(t *testing.T) {
	b := newCfg().tpl("singbox", FormatSingbox, `{
  "outbounds": [
    {"type": "selector", "tag": "Smart", "outbounds": {{ json (concat .Slots.subscriber.Names .Slots.self_host.Names) }}}
    {{- range .Slots.subscriber.Outbounds }},{{ json . }}{{ end }}
    {{- range .Slots.self_host.Outbounds }},{{ json . }}{{ end }}
  ],
  "route": {"rules": [{"action": "sniff"}{{ range .Slots.rules.SingboxRules }},{{ json . }}{{ end }}]}
}`,
		Slot{Name: "subscriber", Kind: SlotLink, Format: FormatSingbox},
		Slot{Name: "self_host", Kind: SlotLink, Format: FormatSingbox, Default: "https://example.com/self-host.json"},
		Slot{Name: "rules", Kind: SlotRules, Default: testRules})
	link := b.node(ConfigLink, &LinkData{Name: "airport", URL: "https://example.com/airport.json", Format: FormatSingbox, Prefix: "WC-", StripEmoji: true})
	cfg := b.node(ConfigConfig, &ConfigData{Name: "sb", Template: "singbox", Out: "singbox/config.json"})
	b.wire(link, cfg, "subscriber")

	plan, _ := b.render(nil)
	if got := strings.Join(plan.URLs, " "); got != "https://example.com/airport.json https://example.com/self-host.json" {
		t.Fatalf("urls = %q (the wired link, then the default of the slot left alone)", got)
	}
	fetched := body("https://example.com/airport.json", airport)
	fetched["https://example.com/self-host.json"] = Fetched{Body: []byte(selfHost)}
	_, result := b.render(fetched)
	if result.HasErrors() {
		t.Fatalf("%+v", result)
	}
	content := result.Outputs[0].Content
	for _, want := range []string{
		`"tag": "WC-香港01"`,
		`"tag": "WC-剩余流量：84GB"`,
		`"tag": "Snell-SG"`,
		"\"WC-香港01\",\n        \"WC-剩余流量：84GB\",\n        \"Snell-SG\"",
		`"rule_set": "Direct"`,
		`"server_port": 443`,
	} {
		if !strings.Contains(content, want) {
			t.Errorf("missing %q in\n%s", want, content)
		}
	}
	if strings.Index(content, `"type": "trojan"`) > strings.Index(content, `"server": "a.example.com"`) {
		t.Errorf("the keys of a fetched outbound must keep their order:\n%s", content)
	}
}

func TestSingboxLinkProblems(t *testing.T) {
	for name, tc := range map[string]struct {
		fetched map[string]Fetched
		want    string
	}{
		"not fetched":  {nil, "was not fetched"},
		"fetch failed": {map[string]Fetched{"https://example.com/l": {Error: "HTTP 503"}}, "HTTP 503"},
		"not sing-box": {body("https://example.com/l", "proxies:\n  - name: a"), "not a sing-box subscription"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCfg().tpl("t", FormatSingbox, `{}`, Slot{Name: "l", Kind: SlotLink, Format: FormatSingbox, Default: "https://example.com/l"})
			b.node(ConfigConfig, &ConfigData{Name: "c", Template: "t", Out: "c.json"})
			_, result := b.render(tc.fetched)
			if len(result.Outputs) != 1 || result.Outputs[0].Content != "" || !strings.Contains(result.Outputs[0].Error, tc.want) {
				t.Fatalf("%+v", result)
			}
		})
	}
}

func TestSingboxResultMustBeJSON(t *testing.T) {
	b := newCfg().tpl("t", FormatSingbox, `{"a": [1,]}`)
	b.node(ConfigConfig, &ConfigData{Name: "c", Template: "t", Out: "c.json"})
	_, result := b.render(nil)
	if !strings.Contains(result.Outputs[0].Error, "not valid JSON") {
		t.Fatalf("%+v", result)
	}
}

func TestSurgeConfigIsChecked(t *testing.T) {
	b := newCfg().tpl("surge", FormatSurge, "[Proxy]\nA = trojan, a.example.com, 443, password=x\n[Proxy Group]\nProxy = select, A, DIRECT\nFinal = select, Proxy\n[Rule]\n{{ .Slots.rules.Surge }}\nFINAL,Final\n",
		Slot{Name: "rules", Kind: SlotRules, Default: "RULE-SET,https://example.com/Surge/Google.list,Proxy,extended-matching"})
	b.node(ConfigConfig, &ConfigData{Name: "surge", Template: "surge", Out: "surge.conf"})
	if _, result := b.render(nil); result.HasErrors() {
		t.Fatalf("%+v", result)
	}
	// A rule that sends traffic to a policy that does not exist is what Surge itself refuses.
	b.set.Templates[0].Slots[0].Default = "RULE-SET,https://example.com/Surge/Google.list,Nope"
	if _, result := b.render(nil); !strings.Contains(result.Outputs[0].Error, `uses "Nope"`) {
		t.Fatalf("%+v", result)
	}
}

func TestTemplateErrorsAreReportedOnTheConfig(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"unknown slot": {`{{ .Slots.nope }}`, "nope"},
		"bad syntax":   {`{{ range }}`, "range"},
		"unknown func": {`{{ nope }}`, "nope"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newCfg().tpl("t", FormatSurge, tc.body)
			id := b.node(ConfigConfig, &ConfigData{Name: "c", Template: "t", Out: "c.conf"})
			_, result := b.render(nil)
			o := result.Outputs[0]
			if o.Content != "" || !strings.Contains(o.Error, tc.want) {
				t.Fatalf("%+v", o)
			}
			if len(result.Issues) != 1 || result.Issues[0].NodeID != id {
				t.Errorf("the canvas needs an issue on the config node: %+v", result.Issues)
			}
		})
	}
}

func TestPlanReportsWiresThatCannotWork(t *testing.T) {
	b := newCfg().tpl("t", FormatClash, `x`,
		Slot{Name: "text", Kind: SlotText},
		Slot{Name: "rules", Kind: SlotRules},
		Slot{Name: "sb", Kind: SlotLink, Format: FormatSingbox})
	text := b.node(ConfigText, &TextData{Name: "a"})
	text2 := b.node(ConfigText, &TextData{Name: "b"})
	rules := b.node(ConfigRules, &RulesData{Name: "r"})
	clashLink := b.node(ConfigLink, &LinkData{Name: "clash link", Format: FormatClash})
	cfg := b.node(ConfigConfig, &ConfigData{Name: "c", Template: "t", Out: "c.yaml"})
	other := b.node(ConfigConfig, &ConfigData{Name: "other", Template: "t", Out: "other.yaml"})
	b.wire(rules, cfg, "text")   // wrong kind
	b.wire(clashLink, cfg, "sb") // wrong link format
	b.wire(text, cfg, "nope")    // no such slot
	b.wire(text, cfg, "text")    // fine
	b.wire(text2, cfg, "text")   // second wire into the slot
	b.wire(cfg, other, "text")   // from a config: nothing to wire
	b.wire(text, text2, "x")     // into something that is not a config
	b.wire("ghost", cfg, "text") // to nowhere

	plan := PlanConfigs(b.set, nil)
	for _, want := range []string{
		`slot "text" takes text, and r is rules`,
		`slot "sb" wants a singbox link, and clash link is a clash link`,
		`has no slot "nope"`,
		`slot "text" has two wires`,
		`c has no output to wire`,
		`a is wired into b, which is not a config`,
		`"ghost"`,
	} {
		if !slices.ContainsFunc(plan.Issues, func(i issue.Issue) bool { return strings.Contains(i.Message, want) }) {
			t.Errorf("no issue says %q; got %+v", want, plan.Issues)
		}
	}
}

func TestPlanChecksTemplateAndOutputOfEachConfig(t *testing.T) {
	b := newCfg().tpl("t", FormatSurge, `x`)
	b.node(ConfigConfig, &ConfigData{Name: "no template", Template: "gone", Out: "a"})
	b.node(ConfigConfig, &ConfigData{Name: "escapes", Template: "t", Out: "../a"})
	b.node(ConfigConfig, &ConfigData{Name: "empty", Template: "t", Out: ""})
	b.node(ConfigConfig, &ConfigData{Name: "dot", Template: "t", Out: "./"})
	b.node(ConfigConfig, &ConfigData{Name: "one", Template: "t", Out: "same"})
	b.node(ConfigConfig, &ConfigData{Name: "two", Template: "t", Out: "./same"})
	_, result := b.render(nil)
	byName := map[string]string{}
	for _, o := range result.Outputs {
		byName[o.Name] = o.Error
	}
	for name, want := range map[string]string{
		"no template": `template "gone" does not exist`,
		"escapes":     "inside the output directory",
		"empty":       "inside the output directory",
		"dot":         "inside the output directory",
		"two":         "also used by one",
	} {
		if !strings.Contains(byName[name], want) {
			t.Errorf("%s: %q", name, byName[name])
		}
	}
	if byName["one"] != "" {
		t.Errorf("the first of two configs with one file is fine: %q", byName["one"])
	}
}

func TestOnlyRendersTheNamedConfigsAndOneFailureDoesNotStopTheRest(t *testing.T) {
	b := newCfg().tpl("ok", FormatSurge, `fine`).tpl("bad", FormatSurge, `{{ .Slots.nope }}`)
	good := b.node(ConfigConfig, &ConfigData{Name: "good", Template: "ok", Out: "good"})
	b.node(ConfigConfig, &ConfigData{Name: "broken", Template: "bad", Out: "broken"})
	_, result := b.render(nil)
	if len(result.Outputs) != 2 || result.Outputs[0].Content != "fine" || result.Outputs[1].Error == "" {
		t.Fatalf("%+v", result.Outputs)
	}
	for _, only := range [][]string{{"good"}, {good}} {
		if _, result = b.render(nil, only...); len(result.Outputs) != 1 || result.Outputs[0].Name != "good" {
			t.Errorf("only %v: %+v", only, result.Outputs)
		}
	}
}

func TestTemplateRendersOnItsOwnWithDefaults(t *testing.T) {
	b := newCfg().tpl("t", FormatSurge, "{{ .Slots.header }}|{{ .Slots.l.URL }}",
		Slot{Name: "header", Kind: SlotText, Default: "H"},
		Slot{Name: "l", Kind: SlotLink, Format: FormatClash, Default: "https://example.com/surge"})
	result := PlanTemplate(b.set, "t").Render(nil)
	if len(result.Outputs) != 1 || result.Outputs[0].Content != "H|https://example.com/surge" {
		t.Fatalf("%+v", result)
	}
	if plan := PlanTemplate(b.set, "nope"); len(plan.Issues) != 1 {
		t.Errorf("an unknown template is an issue: %+v", plan.Issues)
	}
}

func TestStripNoise(t *testing.T) {
	for in, want := range map[string]string{
		"🇭🇰 香港 01":        "香港01",
		"US  Node\t2":     "USNode2",
		"⚡ Fast ✨":        "Fast",
		"👨‍👩‍👧 Family 1️⃣": "Family1",
		"🫡 Node 🩵":       "Node",
		"剩余流量：84GB":       "剩余流量：84GB",
		"plain":           "plain",
	} {
		if got := stripNoise(in); got != want {
			t.Errorf("stripNoise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseConfigs(t *testing.T) {
	good := `{"version":1,"templates":[{"name":"a","format":"clash","body":"x","slots":[{"name":"header","kind":"text","default":"d"},{"name":"sub","kind":"link","format":"clash"}]}],
	  "nodes":[{"id":"n1","type":"link","position":{"x":1,"y":2},"data":{"name":"l","url":"u","format":"clash"}},{"id":"n2","type":"config","data":{"name":"c","template":"a","out":"o"}}],"edges":[]}`
	set, err := ParseConfigs([]byte(good))
	if err != nil || len(set.Nodes) != 2 || set.Nodes[0].Data.(*LinkData).URL != "u" || set.Nodes[1].Data.(*ConfigData).Template != "a" {
		t.Fatalf("got %+v, %v", set, err)
	}
	again, err := ParseConfigs([]byte(FormatConfigs(set)))
	if err != nil || again.Templates[0].Slots[1].Format != "clash" || again.Nodes[0].Position.Y != 2 {
		t.Fatalf("the file text does not read back: %v", err)
	}
	node := func(extra string) string { return `{"version":1,"templates":[],"nodes":[` + extra + `],"edges":[]}` }
	tpl := func(extra string) string {
		return `{"version":1,"templates":[` + extra + `],"nodes":[],"edges":[]}`
	}
	for name, tc := range map[string]struct{ in, want string }{
		"version":         {`{"version":2}`, "unsupported version"},
		"missing version": {`{}`, "unsupported version 0"},
		"other json":      {`{"AUTH_TOKEN":"x"}`, "unsupported version 0"},
		"null":            {`null`, "must be a JSON object"},
		"not json":        {`{`, "configs:"},
		"unknown type":   {node(`{"id":"a","type":"server"}`), `unknown type "server"`},
		"same id":        {node(`{"id":"a","type":"text"},{"id":"a","type":"text"}`), "used twice"},
		"no id":          {node(`{"type":"text"}`), "id is empty"},
		"template twice": {tpl(`{"name":"a","format":"clash"},{"name":"a","format":"clash"}`), "defined twice"},
		"format":         {tpl(`{"name":"a","format":"yaml"}`), "format must be"},
		"slot name":      {tpl(`{"name":"a","format":"clash","slots":[{"name":"self-host","kind":"text"}]}`), "letters, digits and _"},
		"slot twice":     {tpl(`{"name":"a","format":"clash","slots":[{"name":"x","kind":"text"},{"name":"x","kind":"text"}]}`), `slot "x" is defined twice`},
		"slot kind":      {tpl(`{"name":"a","format":"clash","slots":[{"name":"x","kind":"file"}]}`), "kind must be"},
		"link format":    {tpl(`{"name":"a","format":"clash","slots":[{"name":"x","kind":"link"}]}`), "needs a format"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseConfigs([]byte(tc.in)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

const surgeList = `[Proxy]
# Snell
Snell-SG = snell, sg.example.com, 8500, psk=x, version=6
🇭🇰 HK 01 = trojan, hk.example.com, 443, password=y
[Proxy Group]
Ignored = select, Snell-SG
[Rule]
FINAL,DIRECT
`

func TestSurgeLinksAreFetchedAndTheirProxiesBecomeNamesAndLines(t *testing.T) {
	b := newCfg().tpl("surge", FormatSurge, `[Proxy]
{{ .Slots.mine.Text }}
[Proxy Group]
Proxy = select, {{ join ", " .Slots.mine.Names }}, DIRECT
Final = select, Proxy
[Rule]
FINAL,Final
`,
		Slot{Name: "mine", Kind: SlotLink, Format: FormatSurge},
		Slot{Name: "clash", Kind: SlotLink, Format: FormatClash, Default: "https://example.com/clash"})
	link := b.node(ConfigLink, &LinkData{Name: "mine", URL: "https://example.com/surge.conf", Format: FormatSurge, Prefix: "S-", StripEmoji: true})
	cfg := b.node(ConfigConfig, &ConfigData{Name: "surge", Template: "surge", Out: "surge.conf"})
	b.wire(link, cfg, "mine")

	plan, _ := b.render(nil)
	if got := strings.Join(plan.URLs, " "); got != "https://example.com/surge.conf" {
		t.Fatalf("urls = %q (a Surge link is fetched, a Clash link is not)", got)
	}
	_, result := b.render(body("https://example.com/surge.conf", surgeList))
	if result.HasErrors() {
		t.Fatalf("%+v", result)
	}
	want := `[Proxy]
S-Snell-SG = snell, sg.example.com, 8500, psk=x, version=6
S-HK01 = trojan, hk.example.com, 443, password=y
[Proxy Group]
Proxy = select, S-Snell-SG, S-HK01, DIRECT
Final = select, Proxy
[Rule]
FINAL,Final
`
	if got := result.Outputs[0].Content; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSurgeListWithoutSectionsIsAllProxies(t *testing.T) {
	names, lines := parseSurgeProxies("# a list as policy-path serves it\nA = trojan, a, 1\n\nB=snell, b, 2\n", func(s string) string { return s })
	if strings.Join(names, ",") != "A,B" || lines[1] != "B = snell, b, 2" {
		t.Fatalf("%v %v", names, lines)
	}
}

func TestSurgeGroupWithNothingInItIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		bad  bool
	}{
		"no members":        {"[Proxy Group]\nG = select\n", true},
		"only options":      {"[Proxy Group]\nG = url-test, url=http://x, interval=300\n", true},
		"members":           {"[Proxy Group]\nG = select, DIRECT\n", false},
		"include-all":       {"[Proxy Group]\nG = select, include-all-proxies=1\n", false},
		"include-other":     {"[Proxy Group]\nH = select, DIRECT\nG = select, include-other-group=H\n", false},
		"policy-path":       {"[Proxy Group]\nG = select, policy-path=https://example.com/list\n", false},
		"proxy section too": {"[Proxy]\nA = trojan, a, 1\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			err := checkSurge(tc.text)
			if tc.bad != (err != nil && strings.Contains(err.Error(), "has no members")) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPlanOnlyScopesEdgesAndRejectsInvalidWiresOnTarget(t *testing.T) {
	b := newCfg().tpl("t", FormatSurge, `{{ .Slots.hdr }}`, Slot{Name: "hdr", Kind: SlotText, Default: "DEFAULT"})
	txt := b.node(ConfigText, &TextData{Name: "h", Text: "custom"})
	good := b.node(ConfigConfig, &ConfigData{Name: "good", Template: "t", Out: "good.conf"})
	bad := b.node(ConfigConfig, &ConfigData{Name: "bad", Template: "t", Out: "bad.conf"})
	b.wire(txt, good, "hdr")
	b.wire(txt, bad, "missing-slot")

	// Unselected broken config must not poison `only=["good"]`.
	plan := PlanConfigs(b.set, []string{"good"})
	if len(plan.Issues) != 0 {
		t.Fatalf("unexpected issues for only=[good]: %+v", plan.Issues)
	}
	res := plan.Render(nil)
	if res.HasErrors() || len(res.Outputs) != 1 || res.Outputs[0].Content != "custom" {
		t.Fatalf("unexpected render result for good: %+v", res)
	}

	// Selected config with an invalid wire must fail rather than rendering slot defaults.
	_, badRes := b.render(nil, "bad")
	if !badRes.HasErrors() || len(badRes.Outputs) != 1 || badRes.Outputs[0].Error == "" || badRes.Outputs[0].Content != "" {
		t.Fatalf("expected error on bad config, got %+v", badRes)
	}

	// cleanOut hardening: trailing slash, backslash, and drive prefixes are rejected.
	for _, out := range []string{"dir/", `a\b`, `C:out.conf`} {
		if got := cleanOut(out); got != "" {
			t.Errorf("cleanOut(%q) = %q, want empty", out, got)
		}
	}
}

func TestRulesValuePreservesQueryTokensSupportsCustomRewritesAndRejectsMalformedURLs(t *testing.T) {
	rv, err := newRulesValue(FormatClash, "DOMAIN-SET,https://rules.example.com/Surge/China/China_Domain.list?token=abc,China\n", RulesOptions{})
	if err != nil {
		t.Fatalf("newRulesValue: %v", err)
	}
	if !strings.Contains(rv.Clash, "China_Domain:\n") || !strings.Contains(rv.Clash, "- RULE-SET,China_Domain,China") {
		t.Errorf("clash provider name included query string:\n%s", rv.Clash)
	}
	if !strings.Contains(rv.Clash, "https://rules.example.com/Clash/China/China_Domain.yaml?token=abc") {
		t.Errorf("clash URL lost rewrite or query string:\n%s", rv.Clash)
	}
	sbJSON, _ := json.Marshal(rv.SingboxRuleSet[0])
	if !strings.Contains(string(sbJSON), `"tag":"China_Domain"`) ||
		!strings.Contains(string(sbJSON), `"url":"https://rules.example.com/SingBox/China/China_Domain.srs?token=abc"`) ||
		strings.Contains(string(sbJSON), "download_detour") {
		t.Errorf("unexpected default singbox rule_set: %s", sbJSON)
	}

	// Custom per-node rewrites (including host change and suffix stripping) and downloadDetour.
	custom, err := newRulesValue(FormatClash, "DOMAIN-SET,https://src.example.com/Surge/China/China_Domain.list?token=abc,China\n", RulesOptions{
		DownloadDetour: "Proxy",
		ClashRewrites:  []URLRewrite{{From: "src.example.com/Surge/", To: "clash.example.com/"}, {From: ".list", To: ".yaml"}},
		SingboxRewrites: []URLRewrite{
			{From: "src.example.com/Surge/", To: "sb.example.com/"},
			{From: ".list", To: ".srs"},
			{From: "_Domain", To: ""},
		},
	})
	if err != nil {
		t.Fatalf("custom newRulesValue: %v", err)
	}
	if !strings.Contains(custom.Clash, "https://clash.example.com/China/China_Domain.yaml?token=abc") {
		t.Errorf("custom clash rewrite failed:\n%s", custom.Clash)
	}
	customJSON, _ := json.Marshal(custom.SingboxRuleSet[0])
	if !strings.Contains(string(customJSON), `"tag":"China"`) ||
		!strings.Contains(string(customJSON), `"url":"https://sb.example.com/China/China.srs?token=abc"`) ||
		!strings.Contains(string(customJSON), `"download_detour":"Proxy"`) {
		t.Errorf("custom singbox rule_set failed: %s", customJSON)
	}
	rulesJSON, _ := json.Marshal(custom.SingboxRules[0])
	if !strings.Contains(string(rulesJSON), `"rule_set":"China"`) {
		t.Errorf("unexpected singbox rule: %s", rulesJSON)
	}

	for _, bad := range []string{"httpfoo", "http://", "ftp://example.com/a.list"} {
		if _, err := newRulesValue(FormatClash, "RULE-SET,"+bad+",Proxy\n", RulesOptions{}); err == nil {
			t.Errorf("malformed URL %q should be rejected", bad)
		}
	}
	if _, err := ParseConfigs([]byte(`{"version":1,"templates":[],"nodes":[{"id":"r","type":"rules","data":{"name":"r","text":"","clashRewrites":[{"from":"","to":"x"}]}}],"edges":[]}`)); err == nil {
		t.Error("ParseConfigs should reject empty rewrite 'from'")
	}
}

func TestSurgePolicyPathOffline(t *testing.T) {
	const url = "https://example.com/list?key=a#profile"
	const rules = `IP-CIDR,192.0.2.10/32,DIRECT,no-resolve # node
RULE-SET,LAN,DIRECT,no-resolve
RULE-SET,SYSTEM,DIRECT
DOMAIN-SET,https://example.com/ai.list,Proxy,extended-matching
FINAL,Proxy`
	b := newCfg().tpl("mac", FormatSurge, `[Proxy Group]
Nodes = select, policy-path={{ .Slots.sub.URL }}, update-interval=86400
Other = select, DIRECT
Proxy = select, include-other-group="Nodes, Other"
[Rule]
{{ .Slots.rules.Surge }}
[Host]
{{ range .Slots.rules.DomainSets "Proxy" "Special" }}DOMAIN-SET:{{ . }} = server:https://1.1.1.1/dns-query
{{ end }}`, Slot{Name: "sub", Kind: SlotLink, Format: FormatSurge, URLOnly: true, Default: url},
		Slot{Name: "rules", Kind: SlotRules, Default: rules})
	link := b.node(ConfigLink, &LinkData{Name: "remote", URL: url, Format: FormatSurge})
	cfg := b.node(ConfigConfig, &ConfigData{Name: "mac", Template: "mac", Out: "surge/main.conf"})
	b.wire(link, cfg, "sub")
	for _, plan := range []*ConfigPlan{PlanTemplate(b.set, "mac"), PlanConfigs(b.set, nil)} {
		got := plan.Render(nil)
		if len(plan.URLs) != 0 || got.HasErrors() || len(got.Outputs) != 1 {
			t.Fatalf("urls=%v, issues=%v", plan.URLs, got.Issues)
		}
		text := got.Outputs[0].Content
		if !strings.Contains(text, "policy-path="+url+",") || !strings.Contains(text, rules) || !strings.Contains(text, "DOMAIN-SET:https://example.com/ai.list = server:") {
			t.Fatalf("output changed: %q", text)
		}
	}
	b.tpl("inline", FormatSurge, "[Proxy]\n{{ .Slots.sub.Text }}\n", Slot{Name: "sub", Kind: SlotLink, Format: FormatSurge})
	embed := b.node(ConfigConfig, &ConfigData{Name: "embed", Template: "inline", Out: "surge/embedded.conf"})
	b.wire(link, embed, "sub")
	plan, rendered := b.render(body(url, "Node = snell, a.example.com, 443, psk=example\n"))
	if !slices.Equal(plan.URLs, []string{url}) || rendered.HasErrors() || !strings.Contains(rendered.Outputs[1].Content, "Node = snell") {
		t.Fatalf("expected only the inline slot to fetch: %v, %v", plan.URLs, rendered)
	}
}

func TestSurgeURLOnlySlotValidation(t *testing.T) {
	for _, format := range []string{"clash", "singbox", "surge"} {
		data := []byte(`{"version":1,"templates":[{"name":"mac","format":"surge","slots":[{"name":"sub","kind":"link","format":"` + format + `","urlOnly":true}]}]}`)
		set, err := ParseConfigs(data)
		if format == "surge" {
			if err != nil || !set.Templates[0].Slots[0].URLOnly {
				t.Fatalf("parse: %v", err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "urlOnly") {
			t.Errorf("accepted urlOnly for %s: %v", format, err)
		}
	}
}

func TestSurgeDomainSets(t *testing.T) {
	r := &RulesValue{Surge: `RULE-SET,LAN,DIRECT,no-resolve
RULE-SET,https://example.com/ip.list,Proxy
DOMAIN-SET,https://example.com/a?key=1,Special # comment
DOMAIN-SET, https://example.com/b , DIRECT
DOMAIN-SET,https://example.com/a?key=1,Proxy
DOMAIN-SET,https://example.com/c,Proxy,extended-matching`}
	if got := r.DomainSets("Proxy", "Special"); !slices.Equal(got, []string{"https://example.com/a?key=1", "https://example.com/c"}) {
		t.Errorf("selected sets: %v", got)
	}
	if len(r.DomainSets()) != 3 {
		t.Errorf("all sets: %v", r.DomainSets())
	}
	for _, format := range []string{FormatClash, FormatSingbox} {
		if _, err := newRulesValue(format, r.Surge, RulesOptions{}); err == nil {
			t.Errorf("expected %s to reject a non-URL rule set", format)
		}
	}
}

func TestLoonRemoteProxyOffline(t *testing.T) {
	const url = "https://example.com/loon?token=abc"
	const profile = "[Remote Proxy]\nRemote = {{ .Slots.sub.URL }},enabled=true\n[Proxy Group]\nProxy = select,Remote\n"
	b := newCfg().tpl("loon", FormatLoon, profile, Slot{Name: "sub", Kind: SlotLink, Format: FormatLoon})
	link := b.node(ConfigLink, &LinkData{Name: "remote", URL: url, Format: FormatLoon})
	cfg := b.node(ConfigConfig, &ConfigData{Name: "phone", Template: "loon", Out: "loon/phone.conf"})
	b.wire(link, cfg, "sub")
	set, err := ParseConfigs([]byte(FormatConfigs(b.set)))
	if err != nil {
		t.Fatal(err)
	}
	plan := PlanConfigs(set, nil)
	got := plan.Render(nil)
	if len(plan.URLs) != 0 || got.HasErrors() || len(got.Outputs) != 1 || got.Outputs[0].Content != strings.ReplaceAll(profile, "{{ .Slots.sub.URL }}", url) {
		t.Fatalf("urls=%v, result=%+v", plan.URLs, got)
	}
}

func TestSurgeExternalPolicies(t *testing.T) {
	const profile = "[Proxy Group]\nFinal = select,Remote A,DIRECT\n[Rule]\nFINAL,Remote B\n"
	b := newCfg().tpl("surge", FormatSurge, profile)
	b.set.Templates[0].ExternalPolicies = []string{"Remote A", "Remote B"}
	set, err := ParseConfigs([]byte(FormatConfigs(b.set)))
	if err != nil {
		t.Fatal(err)
	}
	got := PlanTemplate(set, "surge").Render(nil)
	if got.HasErrors() || len(got.Outputs) != 1 || got.Outputs[0].Content != profile {
		t.Fatalf("expected unchanged profile: %+v", got)
	}
	set.Templates[0].ExternalPolicies = []string{"Remote B"}
	got = PlanTemplate(set, "surge").Render(nil)
	if !got.HasErrors() || !strings.Contains(got.Outputs[0].Error, "Remote A") {
		t.Fatalf("missing name should still fail: %+v", got)
	}
	set.Templates[0].Format = FormatLoon
	if _, err := ParseConfigs([]byte(FormatConfigs(set))); err == nil {
		t.Fatal("accepted externalPolicies on a Loon template")
	}
}
