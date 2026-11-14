package graph

import (
	"strings"
	"testing"
)

func TestProxyWritesItsClientNodesInTheFormatsItAsksFor(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	p := prx(b, "trojan", "pw", "8400, 9400", func(d *ProxyData) {
		d.Formats = []string{"singbox", "surge"}
		d.Dir = "~/proxies"
		d.AutoWrite = true
	})
	b.Link(p, "deploy", s, "in")
	r := Compile(b.Graph())
	if r.HasErrors() {
		t.Fatalf("issues: %v", r.Issues)
	}
	if got := file(t, r, "proxy/sing-box/trojan-8400-9400.json"); !strings.Contains(got, "US-Trojan-8400") || !strings.Contains(got, "US-Trojan-9400") {
		t.Errorf("sing-box file lacks both ports: %s", got)
	}
	file(t, r, "proxy/surge/trojan-8400-9400.conf")
	if _, found := maybe(r, "proxy/clash/trojan-8400-9400.yaml"); found {
		t.Errorf("clash was not asked for, but is in %v", paths(r))
	}
	var planned []string
	for _, w := range r.Writes {
		if w.NodeID == p.ID {
			planned = append(planned, w.Dir+"/"+w.Name)
		}
	}
	eq(t, planned, []string{"~/proxies/trojan-8400-9400.json", "~/proxies/trojan-8400-9400.conf"})
}

func TestProxyFilesNeedADeploymentAndAPublishSwitch(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	undeployed := prx(b, "anytls", "pw", "8500", func(d *ProxyData) { d.Formats = []string{"clash"} })
	unpublished := prx(b, "trojan", "pw", "8600", func(d *ProxyData) { d.Formats = []string{"clash"}; d.Publish = false })
	b.Link(unpublished, "deploy", s, "in")
	r := Compile(b.Graph())
	for _, path := range paths(r) {
		if strings.HasPrefix(path, "proxy/") {
			t.Errorf("no client file expected, got %s (%s)", path, undeployed.ID)
		}
	}
}

func TestProxyFileNamesMustBeUnique(t *testing.T) {
	b := &Builder{}
	s := srv(b, "US", "us.example.com")
	for _, ports := range []string{"8400", "8401"} {
		p := prx(b, "trojan", "pw", ports, func(d *ProxyData) { d.Formats = []string{"clash"}; d.Name = "mine" })
		b.Link(p, "deploy", s, "in")
	}
	if r := Compile(b.Graph()); !hasIssue(r, "error", `File name "mine" is used twice`) {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestProxyFileNameDefaultsToProtocolAndPorts(t *testing.T) {
	b := &Builder{}
	p := prx(b, "hysteria2", "pw", "9000-9002, 443")
	if got := ProxyFileName(p); got != "hysteria2-9000-9002-443" {
		t.Errorf("ProxyFileName = %q", got)
	}
	p.Proxy().Name = " ../my node/ "
	if got := ProxyFileName(p); got != "my-node" {
		t.Errorf("ProxyFileName with a name = %q", got)
	}
}

// maybe reports whether a generated file exists, without failing the test.
func maybe(r *CompileResult, path string) (string, bool) {
	for _, f := range r.Files {
		if f.Path == path {
			return f.Content, true
		}
	}
	return "", false
}
