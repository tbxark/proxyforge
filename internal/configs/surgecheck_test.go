package configs

import (
	"strings"
	"testing"
)

func TestCheckSurge(t *testing.T) {
	const good = `[General]
loglevel = warning
[Proxy]
A = trojan, a.example.com, 443, password=x
B = snell, b.example.com, 444, psk=y
[Proxy Group]
Proxy = select, A, B, DIRECT
Best = url-test, A, B, url=http://x/generate_204, interval=300
Both = select, Proxy, Best, include-all-proxies=0, hidden=1
[Rule]
# comment
RULE-SET,https://example.com/a.list,Proxy,extended-matching
DOMAIN-SET,https://example.com/b.list,REJECT
AND,((DOMAIN-SUFFIX,a.com),(DEST-PORT,443)),Best
IP-CIDR,10.0.0.0/8,DIRECT,no-resolve,dns-failed
GEOIP,CN,Both
RULE-SET,https://example.com/c.list,HYBRID,update-interval=3600
FINAL,Proxy
`
	if err := checkSurge(good); err != nil {
		t.Fatalf("a valid profile was refused: %v", err)
	}
	for name, tc := range map[string]struct{ text, want string }{
		"node twice":        {"[Proxy]\nA = trojan, a, 1\nA = trojan, b, 2\n", `policy "A" is already defined`},
		"group like a node": {"[Proxy]\nA = trojan, a, 1\n[Proxy Group]\nA = select, A\n", `policy "A" is already defined`},
		"unknown member":    {"[Proxy]\nA = trojan, a, 1\n[Proxy Group]\nG = select, A, Nope\n", `policy group G uses "Nope"`},
		"unknown policy":    {"[Proxy]\nA = trojan, a, 1\n[Rule]\nGEOIP,CN,China,no-resolve\n", `a rule uses "China"`},
		"unknown final":     {"[Rule]\nFINAL,Final\n", `a rule uses "Final"`},
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkSurge(tc.text); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSurgeQuotedOptionsAndComments(t *testing.T) {
	if err := checkSurge("[Proxy Group]\nA = select, DIRECT\nB = select, A\nC = smart, include-other-group=\"A, B\", policy-regex-filter=\"a,b\" # note, ignored\n[Rule]\nFINAL,C // comment, ignored"); err != nil {
		t.Fatal(err)
	}
	if err := checkSurge("[Proxy Group]\nA = select, include-other-group=\"X, Y\", Missing # note"); err == nil || !strings.Contains(err.Error(), "Missing") {
		t.Fatalf("missed explicit unknown member: %v", err)
	}
}
