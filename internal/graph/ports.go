package graph

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// NotAPort marks a token of a port list that is not a number (JavaScript's NaN).
const NotAPort = math.MinInt

var (
	portSplit = regexp.MustCompile(`[\s,]+`)
	portRange = regexp.MustCompile(`^(\d+)-(\d+)$`)
	digits    = regexp.MustCompile(`^\d+$`)
)

// ParsePorts turns `443`, `989, 1989` or `9000-9005` into numbers. Bad tokens become NotAPort so validation can report them.
func ParsePorts(text string) []int {
	var ports []int
	for _, token := range portSplit.Split(text, -1) {
		if token == "" {
			continue
		}
		if m := portRange.FindStringSubmatch(token); m != nil {
			from, _ := strconv.Atoi(m[1])
			to, err := strconv.Atoi(m[2])
			if err != nil || len(m[1]) > 9 || to < from || to-from > 1000 {
				ports = append(ports, NotAPort)
				continue
			}
			for p := from; p <= to; p++ {
				ports = append(ports, p)
			}
			continue
		}
		if n, err := strconv.Atoi(token); digits.MatchString(token) && err == nil {
			ports = append(ports, n)
		} else {
			ports = append(ports, NotAPort)
		}
	}
	return ports
}

// IsPort reports whether n is a usable TCP/UDP port.
func IsPort(n int) bool { return n >= 1 && n <= 65535 }

func portText(n int) string {
	if n == NotAPort {
		return "NaN"
	}
	return strconv.Itoa(n)
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// Slug lower-cases text and joins its words with "-".
func Slug(text string) string {
	return strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(text), "-"), "-")
}
