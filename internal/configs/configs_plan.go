package configs

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"text/template"
	"unicode"

	"github.com/tbxark/proxyforge/internal/issue"
	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// Fetched is what came back for a link: its body, or why there is none.
type Fetched struct {
	URL    string `json:"url"`
	Body   []byte `json:"-"`
	Error  string `json:"error,omitempty"`
	Source string `json:"source,omitempty"` // "network" or "cache"
}

// ConfigOutput is one rendered config.
type ConfigOutput struct {
	NodeID   string `json:"nodeId"`
	Name     string `json:"name"`
	Template string `json:"template"`
	// Path is the config's Out, relative to the output directory.
	Path    string `json:"path"`
	Content string `json:"content"`
	// Error is why it could not be rendered; Content is empty then.
	Error string `json:"error,omitempty"`
}

type ConfigsResult struct {
	Issues  []issue.Issue  `json:"issues"`
	Outputs []ConfigOutput `json:"outputs"`
}

func (r *ConfigsResult) HasErrors() bool {
	return issue.HasErrors(r.Issues) || slices.ContainsFunc(r.Outputs, func(o ConfigOutput) bool { return o.Error != "" })
}

// job is one config to render: a template and the nodes wired into its slots.
type job struct {
	node  *ConfigNode // nil when a template is rendered on its own, with defaults only
	data  *ConfigData
	tpl   *Template
	rules *RulesOptions
	wired map[string]*ConfigNode // slot name -> the node feeding it
	out   string
	// problems are why the job cannot be rendered.
	problems []string
}

// ConfigPlan is what has to be done to render configs: first fetch URLs, then Render.
type ConfigPlan struct {
	Issues []issue.Issue
	// URLs are the links to fetch, each once, in the order they are first needed.
	URLs []string
	jobs []*job
}

// slotLink is the link a subscription slot reads: the wired node's, or the slot's default address.
func (j *job) slotLink(s Slot) (url string, link *LinkData) {
	if n := j.wired[s.Name]; n != nil {
		l := n.Data.(*LinkData)
		return strings.TrimSpace(l.URL), l
	}
	return strings.TrimSpace(s.Default), nil
}

// PlanConfigs checks the canvas and lists what the configs named `only` (all when empty; by name or node id) need.
func PlanConfigs(set *ConfigSet, only []string) *ConfigPlan {
	plan := &ConfigPlan{Issues: []issue.Issue{}}
	nodes := map[string]*ConfigNode{}
	for _, n := range set.Nodes {
		nodes[n.ID] = n
	}
	templates := map[string]*Template{}
	for _, t := range set.Templates {
		templates[t.Name] = t
	}
	fail := func(nodeID, format string, args ...any) {
		plan.Issues = append(plan.Issues, issue.Issue{Level: "error", NodeID: nodeID, Message: fmt.Sprintf(format, args...)})
	}
	failJob := func(j *job, format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		plan.Issues = append(plan.Issues, issue.Issue{Level: "error", NodeID: j.node.ID, Message: msg})
		j.problems = append(j.problems, msg)
	}

	jobs := map[string]*job{}
	selected := map[string]*job{}
	for _, n := range set.Nodes {
		if d, ok := n.Data.(*ConfigData); ok {
			j := &job{node: n, data: d, tpl: templates[d.Template], rules: set.Rules, wired: map[string]*ConfigNode{}}
			jobs[n.ID] = j
			if len(only) == 0 || slices.Contains(only, d.Name) || slices.Contains(only, n.ID) {
				selected[n.ID] = j
			}
		}
	}
	for _, e := range set.Edges {
		source, target := nodes[e.Source], jobs[e.Target]
		if len(only) > 0 && selected[e.Target] == nil {
			continue
		}
		switch {
		case source == nil || nodes[e.Target] == nil:
			if target != nil {
				failJob(target, "A wire joins %q and %q, and one of them does not exist", e.Source, e.Target)
			} else {
				fail("", "A wire joins %q and %q, and one of them does not exist", e.Source, e.Target)
			}
			continue
		case target == nil:
			fail(e.Target, "%s is wired into %s, which is not a config", source.title(), nodes[e.Target].title())
			continue
		case target.tpl == nil:
			continue // reported for the config itself
		}
		slot, ok := target.tpl.slot(e.TargetHandle)
		if !ok {
			failJob(target, "%s: template %q has no slot %q", target.node.title(), target.tpl.Name, e.TargetHandle)
			continue
		}
		var have string
		switch d := source.Data.(type) {
		case *LinkData:
			have = SlotLink
			if slot.Kind == SlotLink && d.Format != slot.Format {
				failJob(target, "%s: slot %q wants a %s link, and %s is a %s link", target.node.title(), slot.Name, slot.Format, source.title(), d.Format)
				continue
			}
		case *RulesData:
			have = SlotRules
		case *TextData:
			have = SlotText
		default:
			failJob(target, "%s: %s has no output to wire", target.node.title(), source.title())
			continue
		}
		if have != slot.Kind {
			failJob(target, "%s: slot %q takes %s, and %s is %s", target.node.title(), slot.Name, slot.Kind, source.title(), have)
			continue
		}
		if prev := target.wired[slot.Name]; prev != nil {
			failJob(target, "%s: slot %q has two wires (%s and %s)", target.node.title(), slot.Name, prev.title(), source.title())
			continue
		}
		target.wired[slot.Name] = source
	}

	outs := map[string]string{}
	for _, n := range set.Nodes {
		j := selected[n.ID]
		if j == nil {
			continue
		}
		if j.tpl == nil {
			fail(n.ID, "%s: choose a template (%q does not exist)", n.title(), j.data.Template)
			j.problems = append(j.problems, fmt.Sprintf("template %q does not exist", j.data.Template))
		}
		if j.out = cleanOut(j.data.Out); j.out == "" {
			fail(n.ID, "%s: the output file must be a path inside the output directory", n.title())
			j.problems = append(j.problems, "the output file must be a path inside the output directory")
		} else if prev, dup := outs[j.out]; dup {
			fail(n.ID, "%s writes to %s, like %s", n.title(), j.out, prev)
			j.problems = append(j.problems, "its output file is also used by "+prev)
		} else {
			outs[j.out] = n.title()
		}
		plan.jobs = append(plan.jobs, j)
	}
	plan.collectURLs()
	return plan
}

// Rendered is the configs the plan will render.
func (p *ConfigPlan) Rendered() []string {
	var names []string
	for _, j := range p.jobs {
		if j.node != nil {
			names = append(names, j.node.title())
		}
	}
	return names
}

// PlanTemplate is the plan for rendering one template with its defaults only, to see what it does before anything is wired.
func PlanTemplate(set *ConfigSet, name string) *ConfigPlan {
	plan := &ConfigPlan{Issues: []issue.Issue{}}
	for _, t := range set.Templates {
		if t.Name == name {
			plan.jobs = append(plan.jobs, &job{tpl: t, rules: set.Rules, wired: map[string]*ConfigNode{}, out: "preview"})
			plan.collectURLs()
			return plan
		}
	}
	plan.Issues = append(plan.Issues, issue.Issue{Level: "error", Message: fmt.Sprintf("no template named %q", name)})
	return plan
}

func (s Slot) needsFetch() bool {
	return s.Kind == SlotLink && (s.Format == FormatSingbox || s.Format == FormatSurge) && !s.URLOnly
}

func (p *ConfigPlan) collectURLs() {
	for _, j := range p.jobs {
		if j.tpl == nil || len(j.problems) > 0 {
			continue
		}
		for _, s := range j.tpl.Slots {
			if !s.needsFetch() {
				continue
			}
			if url, _ := j.slotLink(s); url != "" && !slices.Contains(p.URLs, url) {
				p.URLs = append(p.URLs, url)
			}
		}
	}
}

// Render renders every planned config. One failing does not stop the others.
func (p *ConfigPlan) Render(fetched map[string]Fetched) *ConfigsResult {
	result := &ConfigsResult{Issues: append([]issue.Issue{}, p.Issues...), Outputs: []ConfigOutput{}}
	for _, j := range p.jobs {
		out := ConfigOutput{Path: j.out}
		if j.node != nil {
			out.NodeID, out.Name = j.node.ID, j.node.title()
		}
		if j.tpl != nil {
			out.Template = j.tpl.Name
		}
		if len(j.problems) > 0 {
			out.Error = strings.Join(j.problems, "; ")
		} else if content, err := j.render(fetched); err != nil {
			out.Error = err.Error()
			result.Issues = append(result.Issues, issue.Issue{Level: "error", NodeID: out.NodeID, Message: fmt.Sprintf("%s: %s", cmp.Or(out.Name, out.Template), err)})
		} else {
			out.Content = content
		}
		result.Outputs = append(result.Outputs, out)
	}
	return result
}

// LinkValue is what a link slot holds. Templates reach it as .Slots.<name>.
type LinkValue struct {
	URL string
	// Names are the names of the nodes behind a sing-box or Surge link (rewritten as the link says); empty for URL-only links.
	Names []string
	// Outbounds are the outbound objects of a sing-box link.
	Outbounds []any
	// Lines are the `name = type, ...` lines of a Surge link, and Text is them joined with newlines.
	Lines []string
	Text  string
}

func (j *job) slotValue(s Slot, fetched map[string]Fetched) (any, error) {
	switch s.Kind {
	case SlotText:
		if n := j.wired[s.Name]; n != nil {
			return n.Data.(*TextData).Text, nil
		}
		return s.Default, nil
	case SlotRules:
		var opts RulesOptions
		if j.rules != nil {
			opts = *j.rules
		}
		text := s.Default
		if n := j.wired[s.Name]; n != nil {
			rd := n.Data.(*RulesData)
			text = rd.Text
			if rd.DownloadDetour != "" {
				opts.DownloadDetour = rd.DownloadDetour
			}
			if rd.ClashRewrites != nil {
				opts.ClashRewrites = rd.ClashRewrites
			}
			if rd.SingboxRewrites != nil {
				opts.SingboxRewrites = rd.SingboxRewrites
			}
		}
		rules, err := newRulesValue(j.tpl.Format, text, opts)
		if err != nil {
			return nil, fmt.Errorf("slot %q: %w", s.Name, err)
		}
		return rules, nil
	}
	url, link := j.slotLink(s)
	value := &LinkValue{URL: url, Names: []string{}, Outbounds: []any{}, Lines: []string{}}
	if !s.needsFetch() || url == "" {
		return value, nil
	}
	f, ok := fetched[url]
	switch {
	case !ok:
		return nil, fmt.Errorf("slot %q: %s was not fetched", s.Name, url)
	case f.Error != "":
		return nil, fmt.Errorf("slot %q: %s: %s", s.Name, url, f.Error)
	}
	rename := func(name string) string {
		if link == nil {
			return name
		}
		if link.StripEmoji {
			name = stripNoise(name)
		}
		return link.Prefix + name
	}
	if s.Format == FormatSurge {
		value.Names, value.Lines = parseSurgeProxies(string(f.Body), rename)
		value.Text = strings.Join(value.Lines, "\n")
		return value, nil
	}
	var body struct {
		Outbounds []jsonobj.Obj `json:"outbounds"`
	}
	if err := json.Unmarshal(f.Body, &body); err != nil {
		return nil, fmt.Errorf("slot %q: %s is not a sing-box subscription: %w", s.Name, url, err)
	}
	for _, o := range body.Outbounds {
		tag, _ := o.Get("tag")
		name, _ := tag.(string)
		name = rename(name)
		if _, ok := o.Get("tag"); ok {
			o = o.Set("tag", name)
		}
		value.Names = append(value.Names, name)
		value.Outbounds = append(value.Outbounds, o)
	}
	return value, nil
}

// parseSurgeProxies reads the proxies of a Surge subscription: `name = type, ...` lines, in a [Proxy] section or
// (as a policy-path list is) with no section at all. Comments and other sections are left out. Each name goes
// through rename, and the line is rewritten to match.
func parseSurgeProxies(text string, rename func(string) string) (names, lines []string) {
	names, lines = []string{}, []string{}
	inProxy := true // a list without sections is all proxies
	for raw := range strings.SplitSeq(text, "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//"):
			continue
		case strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]"):
			inProxy = line == "[Proxy]"
			continue
		case !inProxy:
			continue
		}
		name, rest, ok := strings.Cut(line, "=")
		if name = strings.TrimSpace(name); !ok || name == "" {
			continue
		}
		name = rename(name)
		names = append(names, name)
		lines = append(lines, name+" = "+strings.TrimSpace(rest))
	}
	return names, lines
}

// stripNoise removes spaces and emoji from a node name.
func stripNoise(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), r == 0xFEFF, r == 0xFE0E, r == 0xFE0F, r == 0x200C, r == 0x200D, r == 0x20E3:
		case r >= 0x2011 && r <= 0x27BF, r >= 0xE000 && r <= 0xF8FF, r >= 0x1F000 && r <= 0x1FAFF, r >= 0xE0000 && r <= 0xE007F:
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

var templateFuncs = template.FuncMap{
	// json is compact JSON; keys of objects keep their order.
	"json": func(v any) (string, error) {
		b, err := jsonobj.Compact(v)
		return string(b), err
	},
	// indent puts n spaces before every non-empty line.
	"indent": func(n int, s string) string {
		pad := strings.Repeat(" ", n)
		lines := strings.Split(s, "\n")
		for i, line := range lines {
			if line != "" {
				lines[i] = pad + line
			}
		}
		return strings.Join(lines, "\n")
	},
	// list is a list of the given names, to put next to a slot's: concat (list "DIRECT") .Slots.a.Names.
	"list":   func(items ...string) []string { return items },
	"concat": func(lists ...[]string) []string { return slices.Concat(lists...) },
	// join is strings.Join with the separator first, so it reads well in a pipeline.
	"join": func(sep string, items []string) string { return strings.Join(items, sep) },
}

func (j *job) render(fetched map[string]Fetched) (string, error) {
	slots := map[string]any{}
	for _, s := range j.tpl.Slots {
		value, err := j.slotValue(s, fetched)
		if err != nil {
			return "", err
		}
		slots[s.Name] = value
	}
	tpl, err := template.New(j.tpl.Name).Funcs(templateFuncs).Option("missingkey=error").Parse(j.tpl.Body)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, map[string]any{"Slots": slots}); err != nil {
		return "", err
	}
	text := buf.String()
	switch j.tpl.Format {
	case FormatSingbox:
		// Checking and indenting in one step: a template that leaves a stray comma fails here, with the position.
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, []byte(text), "", "  "); err != nil {
			return "", fmt.Errorf("the result is not valid JSON: %w", err)
		}
		pretty.WriteByte('\n')
		return pretty.String(), nil
	case FormatSurge:
		if err := checkSurge(text, j.tpl.ExternalPolicies...); err != nil {
			return "", err
		}
	}
	return text, nil
}
