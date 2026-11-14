package ops

import (
	"fmt"
	"slices"
	"strings"
)

// DiffStat is what changes between two texts.
type DiffStat struct {
	Added, Removed int
}

func (d DiffStat) Same() bool { return d.Added == 0 && d.Removed == 0 }

type edit struct {
	op   byte // ' ' keep, '-' remove, '+' add
	text string
}

// maxEditDistance bounds the work (and memory) of the diff: past this many changed lines the two texts are simply
// shown as one removed block and one added block, which is still a correct diff.
const maxEditDistance = 2000

// lineDiff is a line-based diff. The lines both texts start and end with are kept as they are; what lies between is
// diffed by middleDiff.
func lineDiff(oldLines, newLines []string) []edit {
	head := 0
	for head < len(oldLines) && head < len(newLines) && oldLines[head] == newLines[head] {
		head++
	}
	tail := 0
	for tail < len(oldLines)-head && tail < len(newLines)-head && oldLines[len(oldLines)-1-tail] == newLines[len(newLines)-1-tail] {
		tail++
	}
	out := make([]edit, 0, len(newLines)+len(oldLines)-head-tail)
	for _, line := range oldLines[:head] {
		out = append(out, edit{' ', line})
	}
	out = append(out, middleDiff(oldLines[head:len(oldLines)-tail], newLines[head:len(newLines)-tail])...)
	for _, line := range oldLines[len(oldLines)-tail:] {
		out = append(out, edit{' ', line})
	}
	return out
}

func replaceAll(oldLines, newLines []string) []edit {
	out := make([]edit, 0, len(oldLines)+len(newLines))
	for _, line := range oldLines {
		out = append(out, edit{'-', line})
	}
	for _, line := range newLines {
		out = append(out, edit{'+', line})
	}
	return out
}

// middleDiff is Myers' O(ND) difference: the work grows with the number of changed lines D, not with the size of the
// files, so a few edits in a config of thousands of lines are cheap. A removal comes before the insertion it pairs with.
func middleDiff(oldLines, newLines []string) []edit {
	n, m := len(oldLines), len(newLines)
	if n == 0 || m == 0 {
		return replaceAll(oldLines, newLines)
	}
	limit := min(n+m, maxEditDistance)
	off := limit + 1
	v := make([]int, 2*limit+3) // v[off+k] is the furthest x reached on diagonal k = x - y
	var trace [][]int           // trace[d] is v for diagonals -d..d after round d
	found := -1
	for d := 0; d <= limit && found < 0; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && oldLines[x] == newLines[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				found = d
				break
			}
		}
		trace = append(trace, append([]int(nil), v[off-d:off+d+1]...))
	}
	if found < 0 {
		return replaceAll(oldLines, newLines)
	}
	// Walk back from the end, newest round first, collecting the edits in reverse.
	var rev []edit
	x, y := n, m
	for d := found; d > 0; d-- {
		prev := trace[d-1]
		at := func(k int) int { return prev[k+d-1] }
		k := x - y
		prevK := k - 1
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			prevK = k + 1
		}
		prevX := at(prevK)
		prevY := prevX - prevK
		midX, midY := prevX+1, prevY // a removal moves right...
		if prevK == k+1 {
			midX, midY = prevX, prevY+1 // ...an insertion moves down
		}
		for x > midX && y > midY {
			rev = append(rev, edit{' ', oldLines[x-1]})
			x--
			y--
		}
		if prevK == k+1 {
			y--
			rev = append(rev, edit{'+', newLines[y]})
		} else {
			x--
			rev = append(rev, edit{'-', oldLines[x]})
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, edit{' ', oldLines[x-1]})
		x--
		y--
	}
	slices.Reverse(rev)
	return rev
}

func splitLines(text string) []string {
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// UnifiedDiff compares old with new and returns hunks with `context` unchanged lines around each change, in the usual
// `@@ -a,b +c,d @@` form. The text is empty when nothing changed.
func UnifiedDiff(oldText, newText string, context int) (string, DiffStat) {
	edits := lineDiff(splitLines(oldText), splitLines(newText))
	var stat DiffStat
	for _, e := range edits {
		switch e.op {
		case '+':
			stat.Added++
		case '-':
			stat.Removed++
		}
	}
	if stat.Same() {
		return "", stat
	}
	// Line numbers of every edit in the old and the new text.
	oldNo, newNo := make([]int, len(edits)), make([]int, len(edits))
	o, n := 1, 1
	for i, e := range edits {
		oldNo[i], newNo[i] = o, n
		if e.op != '+' {
			o++
		}
		if e.op != '-' {
			n++
		}
	}
	var out strings.Builder
	for i := 0; i < len(edits); {
		if edits[i].op == ' ' {
			i++
			continue
		}
		// A hunk starts `context` lines before the change and runs until the unchanged stretch is longer than 2*context.
		start := max(i-context, 0)
		end := i
		for last := i; last < len(edits); last++ {
			if edits[last].op != ' ' {
				end = last
				continue
			}
			if last-end > 2*context {
				break
			}
		}
		stop := min(end+context+1, len(edits))
		var oldCount, newCount int
		for _, e := range edits[start:stop] {
			if e.op != '+' {
				oldCount++
			}
			if e.op != '-' {
				newCount++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldNo[start], oldCount, newNo[start], newCount)
		for _, e := range edits[start:stop] {
			out.WriteByte(e.op)
			out.WriteString(e.text)
			out.WriteByte('\n')
		}
		i = stop
	}
	return strings.TrimRight(out.String(), "\n"), stat
}
