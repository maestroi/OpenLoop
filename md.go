package main

import (
	"html"
	"html/template"
	"regexp"
	"strings"
)

// renderMD turns the project's own markdown files into HTML for the dashboard. Everything is HTML-escaped first and only
// a small, fixed set of tags is produced (headings, lists, checkboxes, code, bold, http(s) links), so a file the model
// wrote cannot inject markup or script.
var (
	codeSpanRe = regexp.MustCompile("`([^`]+)`")
	boldRe     = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	linkRe     = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	headRe     = regexp.MustCompile(`^(#{1,4}) +(.*)$`)
	listRe     = regexp.MustCompile(`^\s*[-*] +(.*)$`)
	numRe      = regexp.MustCompile(`^\s*\d+[.)] +(.*)$`)
	tagRe      = regexp.MustCompile(`\[(known|from memory|unsure)\]`)
)

func inlineMD(s string) string {
	s = html.EscapeString(s) // escapes & < > " '
	s = codeSpanRe.ReplaceAllString(s, "<code>$1</code>")
	s = boldRe.ReplaceAllString(s, "<b>$1</b>")
	s = linkRe.ReplaceAllString(s, `<a href="$2" rel="noopener noreferrer" target="_blank">$1</a>`)
	return tagRe.ReplaceAllStringFunc(s, func(m string) string {
		return `<span class="tag t-` + strings.ReplaceAll(m[1:len(m)-1], " ", "-") + `">` + m[1:len(m)-1] + `</span>`
	})
}

func renderMD(src string) template.HTML { return renderMDC(src, nil) }

// renderMDC is renderMD with an optional per-source-line CSS class (for plan/notes colouring).
func renderMDC(src string, cls func(string) string) template.HTML {
	var b strings.Builder
	list, code := "", false
	closeList := func() {
		if list != "" {
			b.WriteString("</" + list + ">")
			list = ""
		}
	}
	open := func(kind string) {
		if list != kind {
			closeList()
			b.WriteString("<" + kind + ">")
			list = kind
		}
	}
	attr := func(l string) string {
		if cls != nil {
			if c := cls(l); c != "" {
				return ` class="` + c + `"`
			}
		}
		return ""
	}
	for _, l := range strings.Split(strings.ReplaceAll(src, "\r", ""), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			closeList()
			if code {
				b.WriteString("</pre>")
			} else {
				b.WriteString("<pre class=mdcode>")
			}
			code = !code
			continue
		}
		if code {
			b.WriteString(html.EscapeString(l) + "\n")
			continue
		}
		switch {
		case strings.TrimSpace(l) == "":
			closeList()
		case headRe.MatchString(l):
			closeList()
			m := headRe.FindStringSubmatch(l)
			n := len(m[1]) + 1
			b.WriteString("<h" + string(rune('0'+n)) + ">" + inlineMD(m[2]) + "</h" + string(rune('0'+n)) + ">")
		case listRe.MatchString(l):
			open("ul")
			item := listRe.FindStringSubmatch(l)[1]
			box := ""
			switch {
			case strings.HasPrefix(item, "[x] "):
				box, item = "<span class=ck>✓</span> ", item[4:]
			case strings.HasPrefix(item, "[ ] "):
				box, item = "<span class=ck>○</span> ", item[4:]
			case strings.HasPrefix(item, "[!] "):
				box, item = "<span class=ck style=color:#ff8a8a>✗</span> ", item[4:]
			}
			b.WriteString("<li" + attr(l) + ">" + box + inlineMD(item) + "</li>")
		case numRe.MatchString(l):
			open("ol")
			b.WriteString("<li>" + inlineMD(numRe.FindStringSubmatch(l)[1]) + "</li>")
		default:
			closeList()
			b.WriteString("<p" + attr(l) + ">" + inlineMD(l) + "</p>")
		}
	}
	closeList()
	if code {
		b.WriteString("</pre>")
	}
	return template.HTML(b.String()) // ponytail: only produced from escaped text above
}

// mdKeys are the dashboard files shown rendered (plan and notes keep their colouring through renderMDC); the log stays raw.
var mdKeys = map[string]bool{"plan": true, "notes": true, "goal": true, "accept": true, "lessons": true, "hints": true, "direction": true, "tools": true, "checks": true, "refs": true}

// openPlanMD renders PLAN.md for the dashboard's Plan tab without the finished `- [x]` items (they are counted in the header and
// stay in Files > PLAN.md); phase headings left with nothing under them are dropped. Blocked items are coloured.
func openPlanMD(plan string) template.HTML {
	var out []string
	for _, l := range strings.Split(plan, "\n") {
		if strings.Contains(l, "- [x]") {
			continue
		}
		out = append(out, l)
	}
	var keep []string
	for i, l := range out {
		if headRe.MatchString(l) {
			has := false
			for _, n := range out[i+1:] {
				if headRe.MatchString(n) {
					break
				}
				if strings.TrimSpace(n) != "" {
					has = true
					break
				}
			}
			if !has {
				continue
			}
		}
		keep = append(keep, l)
	}
	return renderMDC(strings.Join(keep, "\n"), func(l string) string {
		if strings.Contains(l, "- [!]") {
			return "r"
		}
		return ""
	})
}
