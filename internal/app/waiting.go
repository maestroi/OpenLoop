package app

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

// waitsRe: how a plan item says it cannot be met before another one ("red until M1's run carries a plentiful day").
// "after M1" is left out: replacement items tell their history that way.
var waitsRe = regexp.MustCompile(`(?i)\b(?:until|only (?:with|after|once)|depends on|blocked (?:by|behind|on)|waits? (?:for|on))\s+(?:blocked\s+)?(M\d+[a-z]?(?:-[A-Za-z0-9]+)*)`)

// waitsOn returns the blocked item that the open item says it waits for, or "". An item of the blocker's own family
// (M1f or M1-r1 for M1) is a new approach to it and never waits.
func waitsOn(item string, blocked map[string]bool) string {
	for _, m := range waitsRe.FindAllStringSubmatch(item, -1) {
		if blocked[m[1]] && !regexp.MustCompile(`^`+m[1]+`(?:\D|$)`).MatchString(itemKey(item)) {
			return m[1]
		}
	}
	return ""
}

// pickWork is nextIncrement that passes over items waiting for a blocked one. When every open item waits it returns the
// first of them and what it waits for: OpenEmergence spent its sessions on "jobs shift" and "births", both "red until
// M1", while M1 itself stayed blocked (2026-12-22).
func pickWork(path string) (line string, idx int, blocker string, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", -1, "", err
	}
	lines := strings.Split(string(data), "\n")
	blocked := map[string]bool{}
	for _, l := range lines {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(l), "- [!]"); ok {
			blocked[itemKey(strings.TrimSpace(rest))] = true
		}
	}
	idx = -1
	for i, l := range lines {
		rest, ok := strings.CutPrefix(strings.TrimSpace(l), "- [ ]")
		if !ok {
			continue
		}
		rest = strings.TrimSpace(rest)
		b := waitsOn(strings.TrimSpace(strings.TrimPrefix(blockAt(lines, i), "- [ ]")), blocked)
		if b == "" {
			return rest, i, "", nil
		}
		if idx < 0 {
			line, idx, blocker = rest, i, b
		}
	}
	return line, idx, blocker, nil
}

// waitAsked: the lead was asked to reopen the blocker since the loop last had work that waits for nothing. Asked once:
// a lead that will not reopen it must not be run again before every session.
// waitBlocker: the blocker the next lead run is asked about.
var (
	waitAsked   bool
	waitBlocker string
)

func waitNote() string {
	if waitBlocker == "" {
		return ""
	}
	return fmt.Sprintf("\n\nEVERY unchecked item in PLAN.md waits for %[1]s, which is blocked, so no session can close one now. Your job in this run is to reopen %[1]s; this overrides any rule above against adding increments for a blocked or parked item. Read the NEWEST entries about it in NOTES.md, HINTS.md and the wiki first, also those written while working on the items that wait for it: a later finding can correct the cause the blocked item was written around. Say in DIRECTION.md which finding you plan from and what it changes. Then add ONE new `- [ ]` item for %[1]s above the waiting ones (id %[1]s-r1, or the next free number; same check, not weakened; leave the `- [!]` line), with an approach that follows from that finding and not the blocked item's approach reworded. If no finding explains the failure yet, the new item's first step is the experiment that would: remove the suspected cause in a scratch copy, run the check, and follow one failing case step by step. If a waiting item does not really depend on %[1]s, reword it so it no longer says so.", waitBlocker)
}

var numberedItemRe = regexp.MustCompile("^\\s*\\d+[.)]\\s+(`?)[-*]\\s+(\\[[ xX!~]\\]\\s.*)$")

// numberedPlan rewrites items written as "3. `- [ ] M2 ...`" to plain `- [ ]` lines, and only in a plan without any item
// the loop can read. OpenEmergence's goal 5 plan was all like that: 27 items, and the loop called it finished (2026-12-22).
func numberedPlan(path string) int {
	b, ok := readRegular(path)
	if !ok {
		return 0
	}
	lines, n := strings.Split(string(b), "\n"), 0
	for i, l := range lines {
		if planLineRe.MatchString(l) {
			return 0
		}
		if m := numberedItemRe.FindStringSubmatch(l); m != nil {
			t := strings.TrimRight(m[2], " \t")
			if m[1] != "" && strings.Count(t, "`")%2 == 1 { // the closing half of the pair around the item
				t = strings.TrimSuffix(t, "`")
			}
			lines[i] = "- " + t
			n++
		}
	}
	if n > 0 && os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644) != nil {
		return 0
	}
	return n
}
