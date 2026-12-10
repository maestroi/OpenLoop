package main

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// score summarises one run from its openloop.log: speed, attempts per green, and every time the driver had to step in.
type score struct {
	First, Last                               time.Time
	Greens, Failed, Blocked, Leads, Splits    int
	Regressions, CurateFails, WebCancels, Err int
	TDDRed, Consults                          int
	CtxPeak                                   int
	Interventions                             []string // one line per lead ruling, split, block, regression
	Roles                                     []roleStat
}

var (
	tsRe      = regexp.MustCompile(`^\[(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)\]`)
	toolErrRe = regexp.MustCompile(`\((\d+) err\)`)
)

func scoreOf(lines []string) score {
	var s score
	for _, l := range lines {
		if m := tsRe.FindStringSubmatch(l); m != nil {
			if t, err := time.Parse("2006-01-02T15:04:05", m[1]); err == nil {
				if s.First.IsZero() {
					s.First = t
				}
				s.Last = t
			}
		}
		brief := l[:min(len(l), 150)]
		switch {
		case strings.Contains(l, "] green:"):
			s.Greens++
		case strings.Contains(l, "] blocked:"):
			s.Blocked++
			s.Interventions = append(s.Interventions, "block  "+brief)
		case strings.Contains(l, "] attempt ") && strings.Contains(l, " failed"):
			s.Failed++
		case strings.Contains(l, "] lead: "):
			s.Leads++
			s.Interventions = append(s.Interventions, "lead   "+brief)
		case strings.Contains(l, "] split ["):
			s.Splits++
			s.Interventions = append(s.Interventions, "split  "+brief)
		case strings.Contains(l, "] consult ["): // an outside model helped: the number to keep low
			s.Consults++
			s.Interventions = append(s.Interventions, "CONSULT "+brief)
		case strings.Contains(l, "REGRESSION:"):
			s.Regressions++
			s.Interventions = append(s.Interventions, "regress "+brief)
		case strings.Contains(l, "curate produced no usable"):
			s.CurateFails++
		case strings.Contains(l, "tdd: red on old source as required"):
			s.TDDRed++
		}
		if strings.Contains(l, "Cancelled a request for input") {
			s.WebCancels++
		}
		if sessRe.MatchString(l) {
			if m := toolErrRe.FindStringSubmatch(l); m != nil {
				n, _ := strconv.Atoi(m[1])
				s.Err += n
			}
			if c := ctxRe.FindStringSubmatch(l); c != nil {
				f, _ := strconv.ParseFloat(c[1], 64)
				if c[2] == "k" {
					f *= 1000
				}
				s.CtxPeak = max(s.CtxPeak, int(f))
			}
		}
	}
	s.Roles = sessionStats(lines)
	return s
}

func (s score) String() string {
	hours := s.Last.Sub(s.First).Hours()
	per := func(n int) string {
		if hours < 0.05 {
			return "-"
		}
		return fmt.Sprintf("%.1f", float64(n)/hours)
	}
	apg := "-"
	if s.Greens > 0 {
		apg = fmt.Sprintf("%.2f", float64(s.Greens+s.Failed)/float64(s.Greens))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "run       %s -> %s (%.1f h)\n", s.First.Format("2006-01-02 15:04"), s.Last.Format("15:04"), hours)
	fmt.Fprintf(&b, "greens    %d (%s/h)   attempts per green %s   failed attempts %d\n", s.Greens, per(s.Greens), apg, s.Failed)
	fmt.Fprintf(&b, "steering  lead %d, splits %d, blocks %d, regressions %d, outside consults %d\n", s.Leads, s.Splits, s.Blocked, s.Regressions, s.Consults)
	fmt.Fprintf(&b, "quality   tdd gate passed %d, tool errors %d, ctx peak %s\n", s.TDDRed, s.Err, k(s.CtxPeak))
	fmt.Fprintf(&b, "trouble   curator discards %d, web-search cancels %d\n", s.CurateFails, s.WebCancels)
	for _, r := range s.Roles {
		fmt.Fprintf(&b, "  %-10s %-18s n=%-3d avg %-7s ctx %-6s %d tok/s\n", r.Role, r.Model, r.N, r.AvgTime, r.AvgCtx, r.AvgTok)
	}
	if len(s.Interventions) > 0 {
		b.WriteString("driver interventions:\n")
		for _, i := range s.Interventions {
			b.WriteString("  " + i + "\n")
		}
	}
	return b.String()
}

// runScore: `openloop score <repo>...` prints the scoreboard of each repo's log, to compare runs and harnesses.
func runScore(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: openloop score <repo-dir|log-file>...")
		os.Exit(2)
	}
	for _, a := range args {
		path := a
		if fi, err := os.Stat(a); err == nil && fi.IsDir() {
			path = a + "/openloop.log"
		}
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("== %s\n%s\n", a, scoreOf(strings.Split(string(data), "\n")))
	}
	os.Exit(0)
}
