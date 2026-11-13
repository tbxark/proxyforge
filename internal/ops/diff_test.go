package ops

import (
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
