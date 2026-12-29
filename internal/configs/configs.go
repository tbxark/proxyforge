// Package configs renders complete client configs: templates with slots, and a canvas of subscription links, rule lists
// and text wired into them. It knows nothing of the proxy graph (package graph); it works on links and text, not on servers
// and proxies.
package configs

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// A template is a config with holes (slots), each with a default; a canvas of nodes says what goes into the holes:
// subscription links, rule lists, text. A config node picks a template, wires fill its slots, and it writes one file.

const ConfigsVersion = 1

// Formats a template renders; each says how the rendered text is checked.
const (
	FormatSingbox = "singbox"
	FormatClash   = "clash"
	FormatSurge   = "surge"
	FormatLoon    = "loon"
)

var templateFormats = []string{FormatSingbox, FormatClash, FormatSurge, FormatLoon}

// Slot kinds: what may be wired into a slot.
const (
	SlotText = "text"
	// SlotRules takes a Surge rule list, in the shapes of every client (RulesValue).
	SlotRules = "rules"
	// SlotLink takes a subscription link (LinkValue).
	SlotLink = "link"
)

var slotKinds = []string{SlotText, SlotRules, SlotLink}

var slotName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Slot is a hole in a template, reached from its body as `.Slots.<name>`.
type Slot struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Format identifies the subscription served by a link slot (singbox, clash, surge or loon).
	Format string `json:"format,omitempty"`
	// URLOnly lets Surge fetch policy-path subscriptions itself, including on cold offline renders.
	URLOnly bool `json:"urlOnly,omitempty"`
	// Default is used while nothing is wired in: the text, the rule list, or the address of the link.
	Default string `json:"default"`
}

type Template struct {
	Name   string `json:"name"`
	Format string `json:"format"`
	// Body is Go text/template source.
	Body  string `json:"body"`
	Slots []Slot `json:"slots"`
	// ExternalPolicies names policies referenced by a Surge profile but supplied outside it.
	ExternalPolicies []string `json:"externalPolicies,omitempty"`
}

func (t *Template) slot(name string) (Slot, bool) {
	i := slices.IndexFunc(t.Slots, func(s Slot) bool { return s.Name == name })
	if i < 0 {
		return Slot{}, false
	}
	return t.Slots[i], true
}

// Position is where a node sits on the canvas.
type Position struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Edge is a wire from the output of one node to a slot of a config node.
type Edge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	SourceHandle string `json:"sourceHandle"`
	Target       string `json:"target"`
	TargetHandle string `json:"targetHandle"`
}

// ConfigKind is the type of a canvas node.
type ConfigKind string

const (
	ConfigLink   ConfigKind = "link"
	ConfigRules  ConfigKind = "rules"
	ConfigText   ConfigKind = "text"
	ConfigConfig ConfigKind = "config"
)

// LinkData is a subscription link. Its output feeds a link slot of the same Format.
type LinkData struct {
	// Name is only a label on the canvas.
	Name string `json:"name"`
	URL  string `json:"url"`
	// Format is what the link serves: singbox (`{"outbounds": [...]}`), clash, surge or loon.
	Format string `json:"format"`
	// Prefix and StripEmoji rewrite the names of the nodes of a sing-box link: spaces and emoji go, then the prefix is put in front.
	Prefix     string `json:"prefix"`
	StripEmoji bool   `json:"stripEmoji"`
}

// URLRewrite replaces From with To once in a rule-set URL's host and path.
type URLRewrite struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// RulesOptions configures how Surge rule lists are turned into Clash and sing-box rule sets.
type RulesOptions struct {
	DownloadDetour  string       `json:"downloadDetour,omitempty"`
	ClashRewrites   []URLRewrite `json:"clashRewrites,omitempty"`
	SingboxRewrites []URLRewrite `json:"singboxRewrites,omitempty"`
}

// RulesData is a Surge rule list.
type RulesData struct {
	Name            string       `json:"name"`
	Text            string       `json:"text"`
	DownloadDetour  string       `json:"downloadDetour,omitempty"`
	ClashRewrites   []URLRewrite `json:"clashRewrites,omitempty"`
	SingboxRewrites []URLRewrite `json:"singboxRewrites,omitempty"`
}

type TextData struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// ConfigData is a config to produce: a template with its slots wired, and the file it is written to.
type ConfigData struct {
	Name string `json:"name"`
	// Template is the name of a template of the set.
	Template string `json:"template"`
	// Out is the file, relative to ConfigSet.Dir.
	Out string `json:"out"`
}

type ConfigNode struct {
	ID       string     `json:"id"`
	Type     ConfigKind `json:"type"`
	Position Position   `json:"position"`
	Data     any        `json:"data"`
}

func (n *ConfigNode) UnmarshalJSON(b []byte) error {
	var head struct {
		ID       string          `json:"id"`
		Type     ConfigKind      `json:"type"`
		Position Position        `json:"position"`
		Data     json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return err
	}
	var data any
	switch head.Type {
	case ConfigLink:
		data = &LinkData{Format: FormatSingbox}
	case ConfigRules:
		data = &RulesData{}
	case ConfigText:
		data = &TextData{}
	case ConfigConfig:
		data = &ConfigData{}
	default:
		return fmt.Errorf("node %q: unknown type %q", head.ID, head.Type)
	}
	if len(head.Data) > 0 {
		if err := json.Unmarshal(head.Data, data); err != nil {
			return fmt.Errorf("node %q: %w", head.ID, err)
		}
	}
	*n = ConfigNode{ID: head.ID, Type: head.Type, Position: head.Position, Data: data}
	return nil
}

func (n *ConfigNode) title() string {
	var name string
	switch d := n.Data.(type) {
	case *LinkData:
		name = d.Name
	case *RulesData:
		name = d.Name
	case *TextData:
		name = d.Name
	case *ConfigData:
		name = d.Name
	}
	return cmp.Or(name, n.ID)
}

// ConfigSet is the whole configs file.
type ConfigSet struct {
	Version int `json:"version"`
	// Dir is where the configs are written (as typed: `~` and paths relative to the config directory work); empty means `out/configs`.
	Dir       string        `json:"dir"`
	Rules     *RulesOptions `json:"rules,omitempty"`
	Templates []*Template   `json:"templates"`
	Nodes     []*ConfigNode `json:"nodes"`
	Edges     []Edge        `json:"edges"`
}

func EmptyConfigs() *ConfigSet {
	return &ConfigSet{Version: ConfigsVersion, Templates: []*Template{}, Nodes: []*ConfigNode{}, Edges: []Edge{}}
}

// ParseConfigs reads a configs file. It refuses what cannot be worked with at all (unknown node types, duplicate
// ids, templates whose slots cannot be addressed); what is merely unfinished (a wire to nowhere, a config without a
// template) is reported by Plan as issues, so a canvas in the middle of an edit can still be saved.
func ParseConfigs(data []byte) (*ConfigSet, error) {
	set := &ConfigSet{}
	if err := json.Unmarshal(data, set); err != nil {
		return nil, fmt.Errorf("configs: %w", err)
	}
	if trimmed := strings.TrimSpace(string(data)); trimmed == "" || trimmed[0] != '{' {
		return nil, errors.New("configs: must be a JSON object")
	}
	if set.Version != ConfigsVersion {
		return nil, fmt.Errorf("configs: unsupported version %d", set.Version)
	}
	set.Templates = slices.DeleteFunc(set.Templates, func(t *Template) bool { return t == nil })
	set.Nodes = slices.DeleteFunc(set.Nodes, func(n *ConfigNode) bool { return n == nil })
	if set.Templates == nil {
		set.Templates = []*Template{}
	}
	if set.Nodes == nil {
		set.Nodes = []*ConfigNode{}
	}
	if set.Edges == nil {
		set.Edges = []Edge{}
	}
	edgeIDs := map[string]bool{}
	for i := range set.Edges {
		if set.Edges[i].SourceHandle == "" {
			set.Edges[i].SourceHandle = "out"
		}
		id := set.Edges[i].ID
		if id == "" || edgeIDs[id] {
			seq := i + 1
			id = fmt.Sprintf("e-%d", seq)
			for edgeIDs[id] {
				seq++
				id = fmt.Sprintf("e-%d", seq)
			}
			set.Edges[i].ID = id
		}
		edgeIDs[id] = true
	}
	var errs []error
	templates := map[string]bool{}
	for i, t := range set.Templates {
		switch {
		case strings.TrimSpace(t.Name) == "":
			errs = append(errs, fmt.Errorf("templates[%d]: name is empty", i))
		case templates[t.Name]:
			errs = append(errs, fmt.Errorf("template %q is defined twice", t.Name))
		}
		templates[t.Name] = true
		if !slices.Contains(templateFormats, t.Format) {
			errs = append(errs, fmt.Errorf("template %q: format must be one of %s", t.Name, strings.Join(templateFormats, ", ")))
		}
		if len(t.ExternalPolicies) > 0 && t.Format != FormatSurge {
			errs = append(errs, fmt.Errorf("template %q: externalPolicies requires a Surge template", t.Name))
		}
		if t.Slots == nil {
			t.Slots = []Slot{}
		}
		slots := map[string]bool{}
		for _, s := range t.Slots {
			switch {
			case !slotName.MatchString(s.Name):
				errs = append(errs, fmt.Errorf("template %q: slot name %q must be letters, digits and _ (it is used as .Slots.%s)", t.Name, s.Name, s.Name))
			case slots[s.Name]:
				errs = append(errs, fmt.Errorf("template %q: slot %q is defined twice", t.Name, s.Name))
			}
			slots[s.Name] = true
			if !slices.Contains(slotKinds, s.Kind) {
				errs = append(errs, fmt.Errorf("template %q: slot %q: kind must be one of %s", t.Name, s.Name, strings.Join(slotKinds, ", ")))
			}
			if s.URLOnly && (s.Kind != SlotLink || s.Format != FormatSurge) {
				errs = append(errs, fmt.Errorf("template %q: slot %q: urlOnly requires a Surge link", t.Name, s.Name))
			}
			if s.Kind == SlotLink && !slices.Contains(templateFormats, s.Format) {
				errs = append(errs, fmt.Errorf("template %q: slot %q: a link slot needs a format (%s)", t.Name, s.Name, strings.Join(templateFormats, ", ")))
			}
		}
	}
	validateRewrites := func(owner string, rules []URLRewrite) {
		for _, r := range rules {
			if r.From == "" {
				errs = append(errs, fmt.Errorf("%s: rule-set URL rewrite \"from\" cannot be empty", owner))
			}
		}
	}
	if set.Rules != nil {
		validateRewrites("rules", set.Rules.ClashRewrites)
		validateRewrites("rules", set.Rules.SingboxRewrites)
	}
	ids := map[string]bool{}
	for i, n := range set.Nodes {
		switch {
		case n.ID == "":
			errs = append(errs, fmt.Errorf("nodes[%d]: id is empty", i))
		case ids[n.ID]:
			errs = append(errs, fmt.Errorf("node id %q is used twice", n.ID))
		}
		ids[n.ID] = true
		if rd, ok := n.Data.(*RulesData); ok {
			validateRewrites("node "+n.title(), rd.ClashRewrites)
			validateRewrites("node "+n.title(), rd.SingboxRewrites)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return set, nil
}

// FormatConfigs is the file's text: indented JSON with a trailing newline.
func FormatConfigs(set *ConfigSet) string { return jsonobj.MarshalIndent(set) }

// cleanOut is the file name a config writes to, or "" when it is not a path to a file inside the output directory.
func cleanOut(out string) string {
	if out == "" || strings.HasSuffix(out, "/") || strings.Contains(out, "\\") {
		return ""
	}
	clean := path.Clean(out)
	if clean == "." || path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../") || (len(clean) >= 2 && clean[1] == ':') {
		return ""
	}
	return clean
}
