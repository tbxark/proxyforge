package ops

import (
	"slices"
	"strings"
	"testing"
)

func TestUnifiedDiffReportsChangesWithContext(t *testing.T) {
	oldText := "a\nb\nc\nd\ne\nf\ng\nh\ni\nj\n"
	newText := "a\nb\nc\nD\ne\nf\ng\nh\ni\nj\nk\n"
	diff, stat := UnifiedDiff(oldText, newText, 1)
	if stat != (DiffStat{Added: 2, Removed: 1}) {
		t.Errorf("stat = %+v", stat)
	}
	want := "@@ -3,3 +3,3 @@\n c\n-d\n+D\n e\n@@ -10,1 +10,2 @@\n j\n+k"
	if diff != want {
		t.Errorf("diff:\n%s\nwant:\n%s", diff, want)
	}
}

func TestUnifiedDiffOfEqualTextsIsEmpty(t *testing.T) {
	diff, stat := UnifiedDiff("x\ny\n", "x\ny\n", 3)
	if diff != "" || !stat.Same() {
		t.Errorf("diff=%q stat=%+v", diff, stat)
	}
}

func TestUnifiedDiffMergesNearbyChangesIntoOneHunk(t *testing.T) {
	lines := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = string(rune('a' + i%26))
		}
		return out
	}
	oldLines := lines(30)
	newLines := append([]string{}, oldLines...)
	newLines[5], newLines[8] = "X", "Y" // three lines apart: one hunk with context 3
	diff, _ := UnifiedDiff(strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"), 3)
	if n := strings.Count(diff, "@@ -"); n != 1 {
		t.Errorf("hunks = %d\n%s", n, diff)
	}
	newLines[25] = "Z" // far away: a second hunk
	diff, _ = UnifiedDiff(strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"), 3)
	if n := strings.Count(diff, "@@ -"); n != 2 {
		t.Errorf("hunks = %d\n%s", n, diff)
	}
}

func TestUnifiedDiffFromNothingAddsEverything(t *testing.T) {
	diff, stat := UnifiedDiff("", "a\nb\n", 3)
	if stat.Added != 2 || stat.Removed != 0 || !strings.HasPrefix(diff, "@@ -1,0 +1,2 @@") {
		t.Errorf("diff=%q stat=%+v", diff, stat)
	}
}

// A long config with a few edited lines must not cost a table of the whole file squared.
func TestUnifiedDiffOfLongTextsWithSmallChanges(t *testing.T) {
	const n = 40000
	oldLines := make([]string, n)
	for i := range oldLines {
		oldLines[i] = "line " + strings.Repeat("x", i%7) + string(rune('a'+i%26))
	}
	newLines := append([]string{}, oldLines...)
	newLines[n/2] = "changed"
	newLines = append(newLines, "appended")
	diff, stat := UnifiedDiff(strings.Join(oldLines, "\n"), strings.Join(newLines, "\n"), 1)
	if stat != (DiffStat{Added: 2, Removed: 1}) {
		t.Errorf("stat = %+v", stat)
	}
	if !strings.Contains(diff, "-"+oldLines[n/2]+"\n+changed") || !strings.HasSuffix(diff, "+appended") {
		t.Errorf("unexpected diff:\n%s", diff)
	}
}

// Whatever the input, the edits must rebuild both texts, and no shorter script may exist (checked against the
// textbook longest-common-subsequence table).
func TestLineDiffIsMinimalAndRebuildsBothTexts(t *testing.T) {
	seed := uint64(7)
	next := func(n int) int {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int(seed>>33) % n
	}
	random := func() []string {
		out := make([]string, next(14))
		for i := range out {
			out[i] = string(rune('a' + next(4)))
		}
		return out
	}
	for range 3000 {
		a, b := random(), random()
		lcs := make([][]int, len(a)+1)
		for i := range lcs {
			lcs[i] = make([]int, len(b)+1)
		}
		for i := len(a) - 1; i >= 0; i-- {
			for j := len(b) - 1; j >= 0; j-- {
				if a[i] == b[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		var rebuiltOld, rebuiltNew []string
		changes := 0
		for _, e := range lineDiff(a, b) {
			if e.op != '+' {
				rebuiltOld = append(rebuiltOld, e.text)
			}
			if e.op != '-' {
				rebuiltNew = append(rebuiltNew, e.text)
			}
			if e.op != ' ' {
				changes++
			}
		}
		if !slices.Equal(rebuiltOld, a) || !slices.Equal(rebuiltNew, b) {
			t.Fatalf("edits do not rebuild %v -> %v", a, b)
		}
		if want := len(a) + len(b) - 2*lcs[0][0]; changes != want {
			t.Fatalf("%v -> %v: %d changes, the minimum is %d", a, b, changes, want)
		}
	}
}

func TestUnifiedDiffOfUnrelatedLongTextsStaysCheap(t *testing.T) {
	var a, b []string
	for i := range 6000 {
		a = append(a, "old "+strings.Repeat("o", i%5)+string(rune('a'+i%26)))
		b = append(b, "new "+strings.Repeat("n", i%5)+string(rune('a'+i%26)))
	}
	_, stat := UnifiedDiff(strings.Join(a, "\n"), strings.Join(b, "\n"), 3)
	if stat != (DiffStat{Added: 6000, Removed: 6000}) {
		t.Errorf("stat = %+v", stat)
	}
}
