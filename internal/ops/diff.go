package ops

import (
	"fmt"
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

// lineDiff is a line-based diff by longest common subsequence. Configs are a few hundred lines, so the quadratic table is fine.
func lineDiff(oldLines, newLines []string) []edit {
	n, m := len(oldLines), len(newLines)
	// lcs[i][j] = length of the common subsequence of oldLines[i:] and newLines[j:]
	lcs := make([][]int32, n+1)
	for i := range lcs {
		lcs[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if oldLines[i] == newLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []edit
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case oldLines[i] == newLines[j]:
			out = append(out, edit{' ', oldLines[i]})
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out = append(out, edit{'-', oldLines[i]})
			i++
		default:
			out = append(out, edit{'+', newLines[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, edit{'-', oldLines[i]})
	}
	for ; j < m; j++ {
		out = append(out, edit{'+', newLines[j]})
	}
	return out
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
