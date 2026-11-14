package graph

import (
	"slices"
	"testing"
)

func TestSortClientNodesByWeightThenServerThenName(t *testing.T) {
	nodes := []ClientNode{
		{Name: "US-Trojan-8400", ServerName: "US"},
		{Name: "SG-Trojan-8400", ServerName: "SG", Weight: 5},
		{Name: "HK-Trojan-8400", ServerName: "HK"},
		{Name: "SG-AnyTLS-8500", ServerName: "SG", Weight: 5},
		{Name: "HK-Hysteria2-8600", ServerName: "HK"},
	}
	sortClientNodes(nodes)
	var got []string
	for _, n := range nodes {
		got = append(got, n.Name)
	}
	want := []string{"SG-AnyTLS-8500", "SG-Trojan-8400", "HK-Hysteria2-8600", "HK-Trojan-8400", "US-Trojan-8400"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
