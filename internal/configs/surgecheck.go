package configs

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// surgeBuiltin are the policies Surge knows without a definition.
func surgeBuiltin(name string) bool {
	return name == "DIRECT" || name == "HYBRID" || strings.HasPrefix(name, "REJECT")
}

// surgeRuleFlags trail a rule line after its policy.
var surgeRuleFlags = []string{"no-resolve", "extended-matching", "force-remote-dns", "pre-matching", "dns-failed"}

// surgeFields keeps quoted option values together (include-other-group="A, B").
// A comment after whitespace ends the line, but URL fragments and regexes are data.
func surgeFields(line string) []string {
	var fields []string
	start := 0
	quoted := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && quoted:
			i++
		case line[i] == '"':
			quoted = !quoted
		case quoted:
			continue
		case line[i] == ',':
			fields = append(fields, line[start:i])
			start = i + 1
		case i > 0 && (line[i-1] == ' ' || line[i-1] == '\t') && (line[i] == '#' || strings.HasPrefix(line[i:], "//")):
			return append(fields, line[start:i])
		}
	}
	return append(fields, line[start:])
}

// checkSurge reports what Surge itself would refuse in a rendered profile: a policy name defined twice (two nodes
// with one name, a group named like a node), a policy group listing something that does not exist, and a rule that
// sends traffic to a policy that does not exist. Anything it cannot tell is left alone: Surge has many more options
// than the parts looked at here.
func checkSurge(text string, externalPolicies ...string) error {
	section := ""
	defined := map[string]string{}
	type use struct{ line, what, name string }
	var uses []use
	var errs []error
	for n, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line[1 : len(line)-1]
			continue
		}
		where := fmt.Sprintf("line %d", n+1)
		switch section {
		case "Proxy", "Proxy Group":
			name, value, ok := strings.Cut(line, "=")
			name = strings.TrimSpace(name)
			if !ok || name == "" {
				continue
			}
			if prev, dup := defined[name]; dup {
				errs = append(errs, fmt.Errorf("%s: policy %q is already defined in %s; Surge needs unique names", where, name, prev))
			}
			defined[name] = section + ", " + where
			if section == "Proxy Group" {
				fields := surgeFields(value)
				members, sources := 0, false
				for _, f := range fields[1:] { // fields[0] is the group type
					f = strings.TrimSpace(f)
					switch key, _, isOption := strings.Cut(f, "="); {
					case f == "":
					case !isOption:
						members++
						uses = append(uses, use{where, "policy group " + name, f})
					case strings.HasPrefix(key, "include-") || strings.TrimSpace(key) == "policy-path":
						sources = true // the group is filled by Surge itself
					}
				}
				if members == 0 && !sources {
					errs = append(errs, fmt.Errorf("%s: policy group %q has no members", where, name))
				}
			}
		case "Rule":
			fields := surgeFields(line)
			for len(fields) > 2 {
				last := strings.TrimSpace(fields[len(fields)-1])
				if slices.Contains(surgeRuleFlags, last) || strings.Contains(last, "=") {
					fields = fields[:len(fields)-1]
					continue
				}
				break
			}
			if len(fields) >= 2 {
				uses = append(uses, use{where, "a rule", strings.TrimSpace(fields[len(fields)-1])})
			}
		}
	}
	for _, u := range uses {
		if _, ok := defined[u.name]; !ok && !surgeBuiltin(u.name) && !slices.Contains(externalPolicies, u.name) {
			errs = append(errs, fmt.Errorf("%s: %s uses %q, which is not defined", u.line, u.what, u.name))
		}
	}
	return errors.Join(errs...)
}
