package app

import (
	"os"
	"regexp"
	"strings"
)

// A split or the lead sometimes files the same item again in new words (qwenchip-8 had four "--help names the paddle keys"
// items, each failing the same way). dedupePlan drops an unchecked item whose first line is nearly the same as an earlier
// unchecked one (word overlap >= 0.6) and has the same check, with its indented continuation lines. Returns how many it
// dropped.

var wordRe = regexp.MustCompile(`[a-z0-9_-]{3,}`)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range wordRe.FindAllString(strings.ToLower(s), -1) {
		if w != "part" && w != "fix" { // labels, not content
			m[w] = true
		}
	}
	return m
}

func similar(a, b string) bool {
	x, y := words(a), words(b)
	n := 0
	for w := range x {
		if y[w] {
			n++
		}
	}
	u := len(x) + len(y) - n
	return u > 0 && float64(n)/float64(u) >= 0.6
}

func dedupePlan(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var out, kept []string
	dropped, skipping := 0, false
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(l, "- [") {
			skipping = false
			if strings.HasPrefix(l, "- [ ]") {
				for _, k := range kept {
					// the same criterion, not just similar words: two items with different checks are different work, and
					// word overlap alone once dropped them (engineering review OL-21)
					if similar(l[5:], k) && milestoneCheck(l[5:]) == milestoneCheck(k) {
						skipping, dropped = true, dropped+1
						break
					}
				}
				if !skipping {
					kept = append(kept, l[5:])
				}
			}
		} else if skipping && !strings.HasPrefix(l, " ") && l != "" {
			skipping = false // a heading or prose ends the item
		}
		if !skipping {
			out = append(out, l)
		}
	}
	if dropped > 0 {
		os.WriteFile(path, []byte(strings.Join(out, "\n")), 0644)
	}
	return dropped
}
