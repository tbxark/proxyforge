package convert

import (
	"strings"
	"testing"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

func TestSurgeAndMihomoConvertClashStyleProxies(t *testing.T) {
	trojan := jsonobj.O("name", "HK-Trojan-8400", "type", "trojan", "server", "hk.example.com", "port", 8400.0, "password", "pw", "sni", "hk.example.com")
	surge, err := Surge([]jsonobj.Obj{trojan})
	if err != nil || !strings.HasPrefix(surge, "HK-Trojan-8400=trojan,hk.example.com,8400,password=\"pw\"") {
		t.Fatalf("surge = %q, %v", surge, err)
	}
	mihomo, err := Mihomo([]jsonobj.Obj{trojan})
	if err != nil || !strings.Contains(mihomo, `"name":"HK-Trojan-8400"`) {
		t.Fatalf("mihomo = %q, %v", mihomo, err)
	}
}

func TestProxiesTheConverterDropsAreErrorsNamingThem(t *testing.T) {
	// No cipher: sub-store-convert rejects an ss proxy without one, and the caller must hear about it.
	bad := jsonobj.O("name", "Raw", "type", "ss", "server", "x", "port", 1.0)
	if _, err := Mihomo([]jsonobj.Obj{bad}); err == nil || !strings.Contains(err.Error(), "dropped Raw") {
		t.Fatalf("err = %v, want a dropped Raw error", err)
	}
}
