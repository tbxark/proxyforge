package issue

import "testing"

func TestHasErrors(t *testing.T) {
	if HasErrors(nil) {
		t.Fatal("nil issues should not report errors")
	}
	if HasErrors([]Issue{{Level: "warning", Message: "heads up"}}) {
		t.Fatal("warnings alone should not count as errors")
	}
	if !HasErrors([]Issue{{Level: "warning", Message: "w"}, {Level: "error", NodeID: "n1", Message: "bad"}}) {
		t.Fatal("expected error issue to be detected")
	}
}
