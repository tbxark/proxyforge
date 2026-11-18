package jsonobj

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestObjOrderSetMergeCloneAndJSON(t *testing.T) {
	o := O("b", 1, "a", "two&three", "c", true)
	if v, ok := o.Get("a"); !ok || v != "two&three" {
		t.Fatalf("Get(a) = %v, %v", v, ok)
	}
	if _, ok := o.Get("missing"); ok {
		t.Fatal("Get(missing) should return false")
	}

	merged := o.Merge(O("a", "merged", "d", 4))
	if v, _ := o.Get("a"); v != "two&three" {
		t.Fatalf("Merge mutated receiver: %v", o)
	}
	cloned := merged.Clone().Set("b", 2).Set("e", 5)
	if v, _ := merged.Get("b"); v != 1 {
		t.Fatalf("Clone shared backing slice: %v", v)
	}

	compact, err := Compact(cloned)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(compact); got != `{"b":2,"a":"merged","c":true,"d":4,"e":5}` {
		t.Fatalf("Compact = %s", got)
	}

	// Verify HTML characters are not escaped.
	raw, err := Compact(o)
	if err != nil || !strings.Contains(string(raw), `"two&three"`) {
		t.Fatalf("Compact escaped HTML or failed: %s, %v", raw, err)
	}

	var roundtrip Obj
	if err := json.Unmarshal(raw, &roundtrip); err != nil {
		t.Fatal(err)
	}
	if len(roundtrip) != 3 || roundtrip[0].K != "b" || roundtrip[1].K != "a" || roundtrip[2].K != "c" {
		t.Fatalf("roundtrip order mismatch: %#v", roundtrip)
	}

	indented := MarshalIndent(o)
	if !strings.HasSuffix(indented, "\n") || !strings.Contains(indented, "\n  \"b\": 1,") {
		t.Fatalf("MarshalIndent = %q", indented)
	}
}

func TestQuoteAndNumber(t *testing.T) {
	if got := Quote("a&b<c>"); got != `"a&b<c>"` {
		t.Errorf("Quote = %s", got)
	}
	if got := Number(42); got != "42" {
		t.Errorf("Number(42) = %s", got)
	}
	if got := Number(3.5); got != "3.5" {
		t.Errorf("Number(3.5) = %s", got)
	}
}
