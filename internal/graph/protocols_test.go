package graph

import (
	"encoding/base64"
	"strings"
	"testing"
)

const testUUID = "123e4567-e89b-42d3-a456-426614174000"

// zeroKey16 and zeroKey32 are valid keys of the 2022 shadowsocks ciphers (16 and 32 zero bytes).
var zeroKey16, zeroKey32 = base64.StdEncoding.EncodeToString(make([]byte, 16)), base64.StdEncoding.EncodeToString(make([]byte, 32))

func withUUID(p *ProxyData) { p.UUID = testUUID }
func withMethod(m string) func(*ProxyData) {
	return func(p *ProxyData) { p.Method = m }
}

func TestNewProtocolsCheckTheirCredentials(t *testing.T) {
	cases := []struct {
		name    string
		proxy   func(b *Builder) *Node
		problem string // "" when the graph must compile
	}{
		{"vless takes a UUID and no password", func(b *Builder) *Node { return prx(b, "vless", "", "8400", withUUID) }, ""},
		{"vless without a UUID", func(b *Builder) *Node { return prx(b, "vless", "", "8400") }, "the UUID must look like"},
		{"vmess with a malformed UUID", func(b *Builder) *Node {
			return prx(b, "vmess", "", "8400", func(p *ProxyData) { p.UUID = "not-a-uuid" })
		}, "the UUID must look like"},
		{"tuic needs its password as well", func(b *Builder) *Node { return prx(b, "tuic", "", "8400", withUUID) }, "password is required"},
		{"tuic with both", func(b *Builder) *Node {
			return prx(b, "tuic", "tuic-password", "8400", withUUID)
		}, ""},
		{"shadowsocks without a cipher", func(b *Builder) *Node { return prx(b, "shadowsocks", "secret", "8400") }, "pick a cipher"},
		{"legacy shadowsocks takes any password", func(b *Builder) *Node {
			return prx(b, "shadowsocks", "any password", "8400", withMethod("aes-256-gcm"))
		}, ""},
		{"2022 cipher with a key of the right size", func(b *Builder) *Node {
			return prx(b, "shadowsocks", zeroKey16, "8400", withMethod("2022-blake3-aes-128-gcm"))
		}, ""},
		{"2022 cipher with a key of the wrong size", func(b *Builder) *Node {
			return prx(b, "shadowsocks", zeroKey16, "8400", withMethod("2022-blake3-aes-256-gcm"))
		}, "the key must be 32 bytes"},
		{"2022 cipher with a password that is not base64", func(b *Builder) *Node {
			return prx(b, "shadowsocks", "hunter2", "8400", withMethod("2022-blake3-chacha20-poly1305"))
		}, "the key must be 32 bytes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := &Builder{}
			s := srv(b, "US", "us.example.com")
			b.Link(c.proxy(b), "deploy", s, "in")
			r := Compile(b.Graph())
			if c.problem == "" {
				if r.HasErrors() {
					t.Fatalf("unexpected errors: %v", errorsOf(r))
				}
				return
			}
			if !hasIssue(r, "error", c.problem) {
				t.Fatalf("want an error containing %q, got %v", c.problem, errorsOf(r))
			}
		})
	}
}

func TestSurgeWritesTUICAsV5(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Protocols, sd.Formats = []string{"tuic"}, []string{"surge"}
	})
	b.Link(prx(b, "tuic", "tuic-password", "9500", withUUID), "deploy", s, "in").Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("errors: %v", errorsOf(r))
	}
	want := "US-TUIC-9500=tuic-v5,us.example.com,9500,uuid=" + testUUID + ",password=\"tuic-password\""
	text := file(t, r, "client/surge/selfhost.conf")
	if !strings.Contains(text, want) || !strings.Contains(text, "ip-version=v4-only") || !strings.Contains(text, "block-quic=on") {
		t.Errorf("surge config lacks %q with default ip-version/block-quic in\n%s", want, text)
	}
}

func TestNewProtocolsGoIntoEveryFormatTheyCanBeIn(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Protocols = []string{"vmess", "shadowsocks", "vless", "tuic"}
		sd.Formats = []string{"singbox", "clash"}
	})
	b.Link(prx(b, "vmess", "", "8100", withUUID), "deploy", s, "in")
	b.Link(prx(b, "shadowsocks", zeroKey16, "8200", withMethod("2022-blake3-aes-128-gcm")), "deploy", s, "in")
	b.Link(prx(b, "vless", "", "8300", withUUID), "deploy", s, "in")
	b.Link(prx(b, "tuic", "tuic-password", "8400", withUUID), "deploy", s, "in")
	b.Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("errors: %v", errorsOf(r))
	}

	// Server: the shadowsocks inbound has one key and no TLS; the others have users and TLS.
	in := map[string]map[string]any{}
	for _, inbound := range singbox(t, r, "us").Inbounds {
		in[inbound["type"].(string)] = inbound
	}
	if ss := in["shadowsocks"]; ss["method"] != "2022-blake3-aes-128-gcm" || ss["password"] != zeroKey16 || ss["tls"] != nil || ss["users"] != nil {
		t.Errorf("shadowsocks inbound = %v", ss)
	}
	if vless := in["vless"]; vless["tls"] == nil || vless["users"].([]any)[0].(map[string]any)["uuid"] != testUUID {
		t.Errorf("vless inbound = %v", vless)
	}
	if tuic := in["tuic"]; tuic["users"].([]any)[0].(map[string]any)["password"] != "tuic-password" {
		t.Errorf("tuic inbound = %v", tuic)
	}

	// Clients: sing-box outbounds use the protocol's own fields, Clash uses its type names.
	singboxText := file(t, r, "client/sing-box/selfhost.json")
	for _, want := range []string{`"type": "vmess"`, `"type": "shadowsocks"`, `"method": "2022-blake3-aes-128-gcm"`, `"type": "vless"`, `"type": "tuic"`} {
		if !strings.Contains(singboxText, want) {
			t.Errorf("sing-box subscription lacks %s", want)
		}
	}
	clash := file(t, r, "client/clash/selfhost.yaml")
	for _, want := range []string{`"type":"ss"`, `"cipher":"2022-blake3-aes-128-gcm"`, `"type":"vmess"`, `"type":"vless"`, `"type":"tuic"`, `"version":5`, `"alpn":["h3"]`} {
		if !strings.Contains(clash, want) {
			t.Errorf("clash subscription lacks %q", want)
		}
	}
	if strings.Contains(clash, `"type":"shadowsocks"`) {
		t.Error("Clash names shadowsocks ss")
	}
}

func TestSurgeWritesShadowsocksVMessAndVLESS(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Protocols, sd.Formats = []string{"shadowsocks", "vmess", "vless"}, []string{"surge"}
	})
	b.Link(prx(b, "shadowsocks", "legacy-password", "8200", withMethod("aes-256-gcm")), "deploy", s, "in")
	b.Link(prx(b, "vmess", "", "8100", withUUID), "deploy", s, "in")
	b.Link(prx(b, "vless", "", "8300", withUUID), "deploy", s, "in")
	b.Link(s, "nodes", sub, "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("errors: %v", errorsOf(r))
	}
	text := file(t, r, "client/surge/selfhost.conf")
	for _, want := range []string{
		"US-Shadowsocks-8200=ss,us.example.com,8200,encrypt-method=aes-256-gcm,password=\"legacy-password\",ip-version=v4-only,udp-relay=true,block-quic=on",
		"US-VMess-8100=vmess,us.example.com,8100,username=" + testUUID + ",ip-version=v4-only,vmess-aead=true,tls=true,sni=\"us.example.com\",skip-cert-verify=false,block-quic=on,udp-relay=true",
		"US-VLESS-8300 = vless, us.example.com, 8300, username=" + testUUID + ", tls=true, ip-version=v4-only, skip-cert-verify=false, udp-relay=true, block-quic=on",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("surge config lacks\n%s\nin\n%s", want, text)
		}
	}
}

func TestNewSecretMakesUUIDsAndKeysOfTheRightShape(t *testing.T) {
	id, err := NewSecret("uuid")
	if err != nil || !uuidPattern.MatchString(id) || id[14] != '4' {
		t.Fatalf("uuid = %q, %v", id, err)
	}
	for method, size := range map[string]int{"2022-blake3-aes-128-gcm": 16, "2022-blake3-aes-256-gcm": 32, "2022-blake3-chacha20-poly1305": 32} {
		key, err := NewSecret(method)
		if err != nil {
			t.Fatal(err)
		}
		if msg := shadowsocksKeyError(method, key); msg != "" {
			t.Errorf("%s: %s", method, msg)
		}
		if raw, _ := base64.StdEncoding.DecodeString(key); len(raw) != size {
			t.Errorf("%s key has %d bytes, want %d", method, len(raw), size)
		}
	}
	if _, err := NewSecret("nonsense"); err == nil {
		t.Error("an unknown kind must fail")
	}
}

func TestSurgeRejectsACipherItDoesNotKnow(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	sub := b.Add(KindSubscription, func(d any) {
		sd := d.(*SubscriptionData)
		sd.Protocols, sd.Formats = []string{"shadowsocks"}, []string{"surge"}
	})
	b.Link(prx(b, "shadowsocks", zeroKey16, "8200", withMethod("2022-blake3-chacha20-poly1305")), "deploy", s, "in").Link(s, "nodes", sub, "in")
	if r := Compile(b.Graph()); !hasIssue(r, "error", "does not support") {
		t.Errorf("want a Surge cipher error, got %v", errorsOf(r))
	}
}

func TestSurgeSubscriptionBatchPreservesMixedOrderAndUDPRelay(t *testing.T) {
	nodes := []ClientNode{
		{Name: "A-VLESS", Protocol: "vless", Host: "a.example.com", Port: 443, SNI: "a.example.com", UUID: testUUID},
		{Name: "B-Trojan", Protocol: "trojan", Host: "b.example.com", Port: 8443, SNI: "b.example.com", Password: "pw"},
		{Name: "C-VLESS", Protocol: "vless", Host: "c.example.com", Port: 444, SNI: "sub.c.example.com", UUID: testUUID, SkipVerify: true},
		{Name: "D-Snell", Protocol: "snell", Host: "d.example.com", Port: 8300, Password: "0123456789abcdef", Mode: "unshaped"},
		{Name: "E-VMess", Protocol: "vmess", Host: "e.example.com", Port: 8500, SNI: "e.example.com", UUID: testUUID},
	}
	out, err := SurgeSubscription(nodes, []ExtraNode{{Name: "Extra", Surge: "Extra = direct"}})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 7 || lines[0] != "[Proxy]" {
		t.Fatalf("unexpected lines (%d):\n%s", len(lines), out)
	}
	if !strings.HasPrefix(lines[1], "A-VLESS = vless,") ||
		!strings.HasPrefix(lines[2], "B-Trojan=trojan,") || !strings.HasSuffix(lines[2], ",udp-relay=true") ||
		!strings.HasPrefix(lines[3], "C-VLESS = vless,") || !strings.Contains(lines[3], "sni=sub.c.example.com") ||
		!strings.HasPrefix(lines[4], "D-Snell=snell,") ||
		!strings.HasPrefix(lines[5], "E-VMess=vmess,") || !strings.HasSuffix(lines[5], ",udp-relay=true") ||
		lines[6] != "Extra = direct" {
		t.Fatalf("order/flags mismatch:\n%s", out)
	}
}
