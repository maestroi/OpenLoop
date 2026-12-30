package app

// Generic "ground truth" helpers, independent of what the project builds (NES, Game Boy, CHIP-8, anything with a reference):
//   - firstdiff: first differing line of two text files (a trace, a log) with context.
//   - REFERENCES.md: https URLs of specs/test data/known-good traces, downloaded by the driver (the models have no web access).
//   - CHECKS.md: `- **name**: `command`` ground-truth checks; a check that passed once and fails later is bisected to the commit that
//     broke it and queued in PLAN.md as a regression increment.

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"openloop/internal/logx"
	"openloop/internal/redact"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// firstDiff compares two files line by line and reports the first difference with `ctx` identical lines before it.
func firstDiff(pa, pb string, ctx int) (string, error) {
	fa, err := os.Open(pa)
	if err != nil {
		return "", err
	}
	defer fa.Close()
	fb, err := os.Open(pb)
	if err != nil {
		return "", err
	}
	defer fb.Close()
	sa, sb := bufio.NewScanner(fa), bufio.NewScanner(fb)
	sa.Buffer(make([]byte, 1<<20), 16<<20)
	sb.Buffer(make([]byte, 1<<20), 16<<20)
	var prev []string
	for n := 1; ; n++ {
		okA, okB := sa.Scan(), sb.Scan()
		if !okA && !okB {
			return fmt.Sprintf("identical (%d lines)", n-1), nil
		}
		la, lb := "<end of file>", "<end of file>"
		if okA {
			la = sa.Text()
		}
		if okB {
			lb = sb.Text()
		}
		if la != lb {
			var b strings.Builder
			fmt.Fprintf(&b, "first difference at line %d\n  A: %s\n  B: %s\n", n, la, lb)
			if len(prev) > 0 {
				fmt.Fprintf(&b, "the %d identical lines before it:\n", len(prev))
				for _, p := range prev {
					b.WriteString("  " + p + "\n")
				}
			}
			return b.String(), nil
		}
		if prev = append(prev, la); len(prev) > ctx {
			prev = prev[1:]
		}
	}
}

func runFirstDiff(args []string) {
	ctx := 5
	if len(args) == 3 {
		fmt.Sscan(args[2], &ctx)
	} else if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: openloop firstdiff A B [context-lines]")
		os.Exit(2)
	}
	out, err := firstDiff(args[0], args[1], ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	fmt.Print(out)
	if !strings.HasPrefix(out, "identical") {
		os.Exit(1)
	}
	os.Exit(0)
}

// ---- references ----

const (
	maxRefBytes = 200 << 20
	maxRefTotal = 2 << 30
)

func refDir(repo string) string { return filepath.Join(repo, ".git", "openloop-ref") } // inside the repo dir so models can read it; never committed

// refHostOK: any public https host (the user's call: references are documentation and data, wherever they live). The real
// guard is refDialer, which refuses to connect to a non-public address on every hop, so no page can bounce a fetch onto the LAN.
func refHostOK(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return publicIP(ip)
	}
	return host != "" && !strings.EqualFold(host, "localhost") && !strings.HasSuffix(strings.ToLower(host), ".local")
}

var cgnat = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

func publicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() ||
		ip.IsMulticast() || ip.IsInterfaceLocalMulticast() || cgnat.Contains(ip))
}

// refDialer checks the address actually dialed (after DNS), so a name that resolves to 192.168.x.x is refused too.
var refDialer = &net.Dialer{Timeout: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if ip := net.ParseIP(host); err != nil || ip == nil || !publicIP(ip) {
		return fmt.Errorf("refusing %s: not a public address", address)
	}
	return nil
}}

// executable: references are documentation and data only. Refused by name (installers, binaries, scripts) or by content
// (ELF, Windows PE, Mach-O, a #! script), whatever the name says.
var execExtRe = regexp.MustCompile(`(?i)\.(exe|dll|so|dylib|msi|deb|rpm|apk|appimage|dmg|pkg|sh|bash|bat|cmd|ps1|vbs|jar|py|pl|rb|js|mjs|bin\.exe|elf|scr)$`) // not .com: CP/M test programs are data for an emulator; a DOS .com cannot run on the Linux hosts, an MZ one is caught by its header

func executable(name string, head []byte) bool {
	if execExtRe.MatchString(name) {
		return true
	}
	for _, m := range [][]byte{{0x7f, 'E', 'L', 'F'}, {'M', 'Z'}, {'#', '!'}, {0xcf, 0xfa, 0xed, 0xfe}, {0xce, 0xfa, 0xed, 0xfe}, {0xca, 0xfe, 0xba, 0xbe}} {
		if bytes.HasPrefix(head, m) {
			return true
		}
	}
	return false
}

// dropIfExecutable removes path if it is an executable; true if it did.
func dropIfExecutable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	head := make([]byte, 4)
	n, _ := io.ReadFull(f, head)
	f.Close()
	if executable(filepath.Base(path), head[:n]) {
		os.Remove(path)
		return true
	}
	return false
}

// refLine reads one REFERENCES.md bullet: its URL and the optional `file name` right after it. "- https://…/TAP_format:
// what it says, as `.tap`" has neither the colon in its URL nor `.tap` as its name (qwen8080 ZX: 404, 2026-12-17).
func refLine(l string) (url, name string) {
	url = strings.TrimRight(refURLRe.FindString(l), ":.,;")
	if url == "" {
		return "", ""
	}
	_, after, _ := strings.Cut(l, url)
	if m := refNameRe.FindStringSubmatch(strings.TrimLeft(after, " ")); m != nil {
		name = m[1]
	}
	return url, name
}

// fetchReferences downloads the URLs listed in REFERENCES.md (bullets with a URL, optional `file name`; https to public hosts, no executables) into refDir
// and writes INDEX.md there. Already-downloaded files are kept. Failures are logged and skipped.
func fetchReferences(repo string, log *logx.Logger) {
	data := readFirst(repo, "REFERENCES.md", "REFERENCES.txt")
	if data == "" {
		return
	}
	dir := refDir(repo)
	os.MkdirAll(dir, 0755)
	for _, l := range strings.Split(data, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		raw, given := refLine(l)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		name := filepath.Base(u.Path)
		if given != "" {
			name = filepath.Base(given)
		}
		if name == "." || name == "/" || name == "" {
			continue
		}
		dest := filepath.Join(dir, name)
		if _, err := os.Stat(dest); err == nil {
			textifyRef(dest) // files fetched before textifyRef existed, or placed by hand for a URL the loop may not fetch
			continue
		}
		if u.Scheme != "https" || !refHostOK(u.Hostname()) {
			log.Log("references: skipped %q (https to a public host only)", tail(raw, 80))
			continue
		}
		if err := download(u.String(), dest); err != nil {
			log.Log("references: %s: %v", name, err)
			continue
		}
		textifyRef(dest) // grep-friendly for the sessions; sst's data files keep their bytes
		log.Log("references: fetched %s", name)
		if strings.HasSuffix(strings.ToLower(name), ".zip") {
			if err := unzipSafe(dest, dir); err != nil {
				log.Log("references: unzip %s: %v", name, err)
			}
			os.Remove(dest)
		}
	}
	writeRefIndex(dir)
}

// refetchReferences downloads again when REFERENCES.md changed since *seen (the lead writes it after startup, so the
// startup fetch alone would leave a new project without its spec).
func refetchReferences(repo string, seen *time.Time, log *logx.Logger) {
	for _, n := range []string{"REFERENCES.md", "REFERENCES.txt"} {
		if fi, err := os.Stat(repo + "/" + n); err == nil {
			if fi.ModTime().After(*seen) {
				*seen = fi.ModTime()
				fetchReferences(repo, log)
			}
			return
		}
	}
}

func download(u, dest string) error {
	c := &http.Client{Timeout: 10 * time.Minute, Transport: &http.Transport{DialContext: refDialer.DialContext, TLSHandshakeTimeout: 30 * time.Second}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if req.URL.Scheme != "https" || !refHostOK(req.URL.Hostname()) { // every hop is https to a public host (refDialer checks the real address)
			return fmt.Errorf("redirect to disallowed host %q", req.URL.Host)
		}
		return nil
	}}
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "openloop-reference-fetch") // some hosts (Wikipedia) answer 403 to an empty User-Agent
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(resp.Body, maxRefBytes+1))
	f.Close()
	if err == nil && n > maxRefBytes {
		err = fmt.Errorf("over %d MB", maxRefBytes>>20)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if executable(filepath.Base(dest), nil) || dropIfExecutable(tmp) {
		os.Remove(tmp)
		return fmt.Errorf("refused: an executable or script (references are documentation and data only)")
	}
	return os.Rename(tmp, dest)
}

var (
	htmlDropRe  = regexp.MustCompile(`(?is)<(script|style|svg|noscript|head)\b.*?</(script|style|svg|noscript|head)>|<!--.*?-->`)
	htmlBlockRe = regexp.MustCompile(`(?i)<(br|/?p|/?div|/?li|/?h[1-6]|/?tr|/?table|/?pre|/?section|/?article|/?ul|/?ol|/?dt|/?dd|/?blockquote)\b[^>]*>`)
	htmlTagRe   = regexp.MustCompile(`(?s)<[^>]*>`)
	blankRunRe  = regexp.MustCompile(`\n(\s*\n){2,}`)
)

const refLineMax = 300

// textifyRef makes a downloaded text reference grep-friendly: HTML becomes plain text, and lines longer than refLineMax are
// wrapped. A page saved as raw HTML has lines of 60-90 KB, so every grep hit dumped ~50 KB (~13k tokens) into the session:
// that, not the work, is what drove increments into the context cap. Binary files are left alone. Idempotent.
func textifyRef(path string) {
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() || fi.Size() > maxRefBytes { // never follow a planted symlink
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return
	}
	ct := http.DetectContentType(b)
	if !strings.HasPrefix(ct, "text/") {
		return
	}
	s := string(b)
	if strings.HasPrefix(ct, "text/html") {
		s = htmlDropRe.ReplaceAllString(s, "")
		s = htmlBlockRe.ReplaceAllString(s, "\n")
		s = html.UnescapeString(htmlTagRe.ReplaceAllString(s, ""))
		var ls []string
		for _, l := range strings.Split(s, "\n") {
			ls = append(ls, strings.TrimRight(l, " \t\r"))
		}
		s = strings.TrimSpace(blankRunRe.ReplaceAllString(strings.Join(ls, "\n"), "\n\n")) + "\n"
	}
	s = wrapLong(s, refLineMax)
	if s != string(b) {
		os.WriteFile(path, []byte(s), 0644)
	}
}

// wrapLong breaks lines over max bytes at the last space before max (or hard at max when there is none).
func wrapLong(s string, max int) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		for len(l) > max {
			cut := strings.LastIndexByte(l[:max], ' ')
			if cut <= 0 {
				cut = max
				for cut > 0 && !utf8.RuneStart(l[cut]) {
					cut--
				}
				if cut == 0 { // invalid UTF-8: no rune start, cut anyway so the loop always moves forward
					cut = max
				}
			}
			out = append(out, strings.TrimRight(l[:cut], " "))
			l = strings.TrimLeft(l[cut:], " ")
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func unzipSafe(zipPath, dir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	var total int64
	for _, e := range zr.File {
		name := filepath.Clean(e.Name)
		if e.FileInfo().IsDir() || strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			continue
		}
		if total += int64(e.UncompressedSize64); total > maxRefTotal {
			return fmt.Errorf("archive over %d GB", maxRefTotal>>30)
		}
		out := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(out), 0755)
		rc, err := e.Open()
		if err != nil {
			return err
		}
		f, err := os.Create(out)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(f, io.LimitReader(rc, maxRefTotal))
		f.Close()
		rc.Close()
		if err != nil {
			return err
		}
		dropIfExecutable(out) // an archive may carry a binary or script: keep only the documentation and data
	}
	return nil
}

func writeRefIndex(dir string) {
	var names []string
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && fi.Name() != "INDEX.md" {
			r, _ := filepath.Rel(dir, p)
			names = append(names, fmt.Sprintf("- %s (%s)", r, humanSize(fi.Size())))
		}
		return nil
	})
	sort.Strings(names)
	os.WriteFile(filepath.Join(dir, "INDEX.md"), []byte("# Reference material (downloaded by the loop; read-only, never commit or copy)\n\n"+strings.Join(names, "\n")+"\n"), 0644)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// ---- checks and regression bisect ----

type check struct{ Name, Cmd, Milestone string }

var (
	mdCheckRe = regexp.MustCompile("^\\*\\*([^*]+)\\*\\*\\s*(?:\\(([^)]*)\\))?\\s*[:|\\-]*\\s*`([^`]+)`") // any (tag); its first M<n> is the milestone
	bulletRe  = regexp.MustCompile(`^[-*]\s+`)
	refURLRe  = regexp.MustCompile("https?://[^\\s)>\\]`]+")
	refNameRe = regexp.MustCompile("^`([^`]+)`")
)

// readFirst returns the content of the first existing file (CHECKS.md before the older CHECKS.txt).
func readFirst(repo string, names ...string) string {
	for _, n := range names {
		if d, err := os.ReadFile(repo + "/" + n); err == nil {
			return string(d)
		}
	}
	return ""
}

// readChecks parses CHECKS.md: `- **name**: `command“ bullets (or the older `name | command` lines). Headings and prose are ignored.
// readChecks returns the active checks: every check in CHECKS.md except one retired in favour of another (see retired).
func readChecks(repo string) []check {
	all, gone := allChecks(repo), retired(repo)
	if len(gone) == 0 {
		return all
	}
	var out []check
	for _, c := range all {
		if _, ok := gone[c.Name]; !ok {
			out = append(out, c)
		}
	}
	return out
}

func allChecks(repo string) []check {
	_, err := os.Stat(repo + "/CHECKS.md")
	return parseChecks(readFirst(repo, "CHECKS.md", "CHECKS.txt"), err == nil)
}

// retireRe: `- **m1** retired (superseded by m11): Esc now returns to the list, as GOAL.md says`.
var retireRe = regexp.MustCompile("^\\*\\*(.+?)\\*\\*\\s+retired\\s*\\(superseded by\\s+[*`]*([^)*`]+?)[*`]*\\)\\s*:?\\s*(.*)$")

// retired maps each retired check to "superseded by <new>: <why>". A retirement holds only while the superseding
// check is itself an active check whose last run passed, so retiring cannot hide a failure: when <new> fails or
// goes, the old check runs again. Two checks that contradict each other end this way, not in a deadlock. The old one
// may also be a finished plan item's check, by the name the gate reports (`plan <item>`).
func retired(repo string) map[string]string {
	text := readFirst(repo, "CHECKS.md")
	names := map[string]bool{}
	for _, c := range parseChecks(text, true) {
		names[c.Name] = true
	}
	claims := retireClaims(text)
	if len(claims) == 0 {
		return nil
	}
	latest := latestRuns(readCheckRuns(repo, 5000)) // the gate's own window: at 2000 a successor's pass could already be out of it
	all := checksWithout(repo, nil)
	claimed := map[string]bool{} // by the check each note means: two notes that quote commands must not retire each other
	for old, c := range claims {
		for _, n := range retiredNames(old, all) {
			if n != c[0] { // a note quoting the command its successor has too does not retire the successor
				claimed[n] = true
			}
		}
	}
	out := map[string]string{}
	for old, c := range claims {
		by := c[0]
		if claimed[by] || !names[by] || !latest[by].Pass {
			continue
		}
		for _, n := range retiredNames(old, all) {
			if n != by {
				out[n] = "superseded by " + by + ": " + c[1]
			}
		}
	}
	return out
}

// retiredNames: the checks a retirement's <old> means, by exact name or by quoting a check's whole command in backticks.
// OpenGB's sessions wrote "**M8 `./checks/m8.sh`** retired ..." time and again; the command says which check that is.
func retiredNames(old string, all []check) (names []string) {
	for _, c := range all {
		if c.Name == old || strings.HasPrefix(c.Name, "plan ") && c.Name == gateName(old) || strings.Contains(old, "`"+c.Cmd+"`") {
			names = append(names, c.Name)
		}
	}
	return names
}

// retireClaims maps each check a CHECKS.md text says is retired to what supersedes it and why, whether or not it holds.
func retireClaims(text string) map[string][2]string {
	claims := map[string][2]string{}
	for _, raw := range strings.Split(text, "\n") {
		if m := retireRe.FindStringSubmatch(bulletRe.ReplaceAllString(strings.TrimSpace(raw), "")); m != nil {
			claims[strings.TrimSpace(m[1])] = [2]string{strings.TrimSpace(m[2]), strings.TrimSpace(m[3])}
		}
	}
	return claims
}

// parseChecks parses CHECKS.md text (md) or the older CHECKS.txt.
func parseChecks(text string, md bool) []check {
	var out []check
	lines := strings.Split(text, "\n")
	if md {
		lines = joinWrapped(lines)
	}
	for _, raw := range lines {
		l := bulletRe.ReplaceAllString(strings.TrimSpace(raw), "")
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if m := mdCheckRe.FindStringSubmatch(l); m != nil {
			out = append(out, check{strings.TrimSpace(m[1]), strings.TrimSpace(m[3]), milestoneTagRe.FindString(m[2])})
		} else if name, cmd, ok := strings.Cut(l, "|"); ok && (!md || bulletRe.MatchString(raw) && !strings.HasPrefix(l, "**")) && // a **name** bullet without a command right after is prose // in CHECKS.md only a top-level bullet: wrapped prose quoting `a | b` is not a check
			strings.TrimSpace(name) != "" && strings.TrimSpace(cmd) != "" {
			out = append(out, check{strings.Trim(strings.TrimSpace(name), "*`"), strings.Trim(strings.TrimSpace(cmd), "`"), ""})
		}
	}
	return out
}

// joinWrapped puts a check whose command wraps over indented lines back on one line. Such a check was not seen at all:
// OpenGB's first checks never ran, and the retirements that named one as successor never held (2026-12-23).
func joinWrapped(lines []string) (out []string) {
	for _, l := range lines {
		if n := len(out); n > 0 && strings.HasPrefix(out[n-1], "- **") && strings.Count(out[n-1], "`")%2 == 1 &&
			strings.HasPrefix(l, "  ") && !bulletRe.MatchString(strings.TrimSpace(l)) {
			out[n-1] += " " + strings.TrimSpace(l)
			continue
		}
		out = append(out, l)
	}
	return out
}

// checkTimeout is a var so tests can shorten it. OPENLOOP_CHECK_TIMEOUT (a Go duration, e.g. 20m) raises it per project:
// an emulator's full-suite check got slower as the CPU got more correct (qwen8080 sp07 2026-12-21) and 10m forced
// the loop to spend items speeding up checks.
var checkTimeout = envDuration("OPENLOOP_CHECK_TIMEOUT", 10*time.Minute)

func envDuration(name string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(os.Getenv(name)); err == nil && d > 0 {
		return d
	}
	return def
}

// runCheck runs cmd with sh in dir; true = exit 0. The whole process group is killed on timeout.
func runCheck(dir, cmd string) bool {
	ok, _ := runCheckOut(dir, cmd)
	return ok
}

// recordCheck runs a check, times it and appends its run (the result, the output's tail and the duration).
func recordCheck(repo, name, cmd, head string) (bool, string) {
	return recordAttempt(repo, cmd, checkRun{Check: name, Commit: head})
}

func recordAttempt(repo, cmd string, r checkRun) (bool, string) {
	t := time.Now()
	ok, out := runCheckOut(repo, cmd)
	r.Time, r.Secs = time.Now().Unix(), int64(time.Since(t).Seconds())
	r.Pass, r.Metric, r.Tail = ok, parseMetric(out), redact.Redact(out)
	if r.LocalTag != "" {
		r.Tail = "Temporary local tag " + r.LocalTag + "\n" + r.Tail
	}
	appendCheckRun(repo, r)
	return ok, out
}

// The gate accepts a check under either setup. History selects the order,
// never the verdict. Record both attempts so the lead sees the final result.
func gateCheck(repo, head string, c check, taggedFirst map[string]bool) bool {
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(c.Name+"\x00"+c.Cmd)))
	run := func(tag string) bool {
		ok, _ := recordAttempt(repo, c.Cmd, checkRun{Check: c.Name, Commit: head, CommandKey: key, LocalTag: tag})
		return ok
	}
	if taggedFirst[key] {
		return withReleaseTag(repo, run) || run("")
	}
	return run("") || withReleaseTag(repo, run)
}

// runCheckOut is runCheck that also returns the last 2 KB of the combined output. The command gets no secrets (childEnv).
// The verify.sh a check ends in runs apart, under verify.sh's own limit, and once per tree: OpenGB's takes almost all of a
// check's 10 minutes, so its ci-local failed on the clock wherever it ran outside the gate's own round (2026-12-23).
func runCheckOut(dir, cmd string) (bool, string) {
	if thenVerify(cmd) {
		ok, out := runCheckOut(dir, thenVerifyRe.ReplaceAllString(cmd, ""))
		if !ok {
			return false, out
		}
		ok, vout := sharedVerify(dir)
		return ok, out + vout
	}
	limit := checkTimeout
	if verifyOnlyRe.MatchString(cmd) {
		limit = max(limit, verifyTimeout)
	}
	if ownStep(cmd) {
		// the gate runs every acceptance check, each under its own checkTimeout: all of them take far longer than one
		// (qwen8080 2026-12-14: the done-gate item's check was killed at 10m every time and could never pass)
		limit = 6 * time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	c := exec.CommandContext(ctx, "sh", "-c", cmd)
	c.Dir, c.Env = dir, childEnv(os.Environ())
	if ciCmdRe.MatchString(cmd) {
		c.Env = append(c.Env, "OPENLOOP_CI_WAIT="+ciWaitMax().String())
	}
	killGroup(c) // with WaitDelay: a background child holding the pipe cannot hang the loop
	if gateTmp != "" {
		isolate(c, cmd, gateTmp)
	}
	buf := tailBuf{max: 2048}
	c.Stdout, c.Stderr = &buf, &buf
	putBack := guardProtected(dir)
	err := c.Run()
	endGroup(c)
	out := buf.String()
	if ctx.Err() == context.DeadlineExceeded {
		// say so: the killed check's own output reads like any failure, and the session that ran it to the end saw it pass
		// (qwen8080 M7 2026-12-20: sp07 passed after 27 min in the session; the loop's run was killed at 10m, three times)
		out += fmt.Sprintf("\n[openloop] check killed: it ran past the loop's %s limit, so it fails however it would end; make it faster without making it weaker\n", limit)
	}
	if p := putBack(); len(p) > 0 {
		out += fmt.Sprintf("\n[openloop] the check changed %s, which no check may do; put back, and the check fails\n", strings.Join(p, ", "))
		return false, out
	}
	return err == nil, out
}

// firstBad returns the first commit in commits (oldest first) at which pass is false, assuming the check passed before
// commits[0] and fails at the last one (binary search; a non-monotonic history still yields a commit where it flips).
func firstBad(commits []string, pass func(string) bool) string {
	lo, hi := 0, len(commits)-1
	for lo < hi {
		mid := (lo + hi) / 2
		if pass(commits[mid]) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return commits[lo]
}

func gitOut(repo string, args ...string) string {
	out, _ := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	return strings.TrimSpace(string(out))
}

// passesAt checks the command out in a throwaway worktree at commit, after prep changed it.
func passesAt(repo, commit, cmd string, prep ...func(wt string)) bool {
	wt, err := os.MkdirTemp("", "openloop-bisect-")
	if err != nil {
		return true
	}
	defer os.RemoveAll(wt)
	if worktreeGit(repo, "add", "--detach", "-f", wt, commit) != nil {
		return true
	}
	defer worktreeGit(repo, "remove", "--force", wt)
	for _, p := range prep {
		p(wt)
	}
	return runCheck(wt, cmd)
}

func checkStatePath(repo string) string { return filepath.Join(repo, ".git", "openloop-checks") }

func readCheckState(repo string) map[string]string {
	m := map[string]string{}
	data, _ := os.ReadFile(checkStatePath(repo))
	for _, l := range strings.Split(string(data), "\n") {
		if n, sha, ok := strings.Cut(l, "\t"); ok {
			m[n] = sha
		}
	}
	return m
}

func writeCheckState(repo string, m map[string]string) {
	var b strings.Builder
	for n, sha := range m {
		b.WriteString(n + "\t" + sha + "\n")
	}
	os.WriteFile(checkStatePath(repo), []byte(b.String()), 0644)
}

// queueRegression inserts an increment above the first unchecked one unless an unchecked one for this check already exists.
func queueRegression(planPath, name, line string) bool {
	data, err := os.ReadFile(planPath)
	if err != nil {
		return false
	}
	lines := strings.Split(string(data), "\n")
	marker := "regression [" + name + "]"
	at := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "- [ ]") {
			if strings.Contains(t, marker) {
				return false
			}
			if at < 0 {
				at = i
			}
		}
	}
	if at < 0 {
		lines = append(lines, line)
	} else {
		lines = append(lines[:at], append([]string{line}, lines[at:]...)...)
	}
	return os.WriteFile(planPath, []byte(strings.Join(lines, "\n")), 0644) == nil
}

// runNewChecks runs, between items, the checks CHECKS.md gained since the last full run, so the Proof page shows
// their result now instead of "pending" until the milestone closes.
func runNewChecks(repo string, log *logx.Logger) {
	latest := latestRuns(readCheckRuns(repo, 2000))
	head := ""
	for _, c := range readChecks(repo) {
		if _, ran := latest[c.Name]; ran {
			continue
		}
		if head == "" {
			head = gitHead(repo)
		}
		ok, _ := recordCheck(repo, c.Name, c.Cmd, head)
		if ok {
			st := readCheckState(repo)
			st[c.Name] = head
			writeCheckState(repo, st)
		}
		log.Log("new check %q: pass=%v", c.Name, ok)
	}
}

// maybeRegress runs CHECKS.md every triageEvery greens (and once at start). A check that passed at some commit and fails
// now is bisected to the commit that broke it and queued as a regression increment. It never reverts anything.
func maybeRegress(repo, planPath string, greens *int, log *logx.Logger) bool {
	if os.Getenv("OPENLOOP_CHECKS") == "off" {
		return false
	}
	if *greens < triageEvery {
		runNewChecks(repo, log)
		return false
	}
	checks := readChecks(repo)
	if len(checks) == 0 {
		return false
	}
	*greens = 0
	// Checks of the goals before this one run at the DONE gate only: they still guard against regressions there,
	// without each goal making every milestone's check round slower (qwen8080: 33 of 41 checks were the i8080's).
	if earlier, _ := goalChange(repo); len(earlier) > 0 {
		var now []check
		for _, c := range checks {
			if !earlier[c.Name] {
				now = append(now, c)
			}
		}
		if n := len(checks) - len(now); n > 0 {
			log.Log("checks: %d of the earlier goals' checks wait for the DONE gate", n)
		}
		checks = now
	}
	defer liveWork(repo, "checks", fmt.Sprintf("running %d acceptance checks to catch regressions (no model)", len(checks)))()
	head := gitHead(repo)
	state := readCheckState(repo)
	queued := false
	for _, c := range checks {
		ok, _ := recordCheck(repo, c.Name, c.Cmd, head)
		if !ok { // once more, as the guard does: a timing check failed under load (OpenEmergence's G3M6 took 320s
			// instead of 66s while qwen8080's gates ran) and queued a regression against a notes-only commit
			ok, _ = recordCheck(repo, c.Name, c.Cmd, head)
		}
		if ok {
			state[c.Name] = head
			continue
		}
		good, seen := state[c.Name]
		if !seen || good == head {
			log.Log("check %q fails (never passed before; triage handles it)", c.Name)
			continue
		}
		commits := strings.Fields(gitOut(repo, "rev-list", "--reverse", good+".."+head))
		if len(commits) == 0 {
			continue
		}
		if checkGotStricter(repo, good, c.Cmd) {
			log.Log("check %q fails, but as it is written today it fails on %s too, where it last passed: it got stricter, nothing broke (triage handles it)", c.Name, good[:min(7, len(good))])
			delete(state, c.Name)
			continue
		}
		culprit := firstBad(commits, func(sha string) bool { return passesAt(repo, sha, c.Cmd) })
		subj := gitOut(repo, "log", "-1", "--format=%s", culprit)
		log.Log("REGRESSION: check %q passed at %s, fails since %s %q", c.Name, good[:min(7, len(good))], culprit[:min(7, len(culprit))], tail(subj, 80))
		line := fmt.Sprintf("- [ ] regression [%s]: check `%s` passed at %s but fails since %s %q. Read `git show %s`, find why that change broke it and fix it without losing what that change added. (check: `%s`)", c.Name, c.Cmd, good[:min(7, len(good))], culprit[:min(7, len(culprit))], tail(redact.Redact(subj), 80), culprit[:min(7, len(culprit))], c.Cmd)
		if queueRegression(planPath, c.Name, line) {
			queued = true
		}
	}
	writeCheckState(repo, state)
	if queued {
		gitCommit(repo, "openloop: regression queued")
	}
	return queued
}

// ---- .gitignore hygiene ----

const ignoreHeader = "# openloop: build output, caches and debug dumps never belong in git"

// ensureGitignore makes sure build output, caches and debug dumps are ignored, and untracks any that were already committed.
// The loop commits with `git add -A`, so without this a first `cargo build` ends up in history (771 files, 434 MB in one project).
func ensureGitignore(repo string, log *logx.Logger) {
	path := repo + "/.gitignore"
	cur, _ := os.ReadFile(path)
	have := map[string]bool{}
	for _, l := range strings.Split(string(cur), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	want := []string{"node_modules/", "__pycache__/", "*.pyc", "*.o", "*.so", "*.dylib", "*.dll", "*.exe", "*.rlib", "*.rmeta", "*.profraw", "*.dmp", "core", ".DS_Store"}
	if _, err := os.Stat(repo + "/Cargo.toml"); err == nil {
		want = append([]string{"/target"}, want...)
	}
	var add []string
	for _, w := range want {
		if !have[w] && !have[strings.TrimPrefix(w, "/")] {
			add = append(add, w)
		}
	}
	if len(add) > 0 {
		out := string(cur)
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if !have[ignoreHeader] {
			out += ignoreHeader + "\n"
		}
		if os.WriteFile(path, []byte(out+strings.Join(add, "\n")+"\n"), 0644) != nil {
			return
		}
		exec.Command("git", "-C", repo, "add", "--", ".gitignore").Run()
	}
	tracked, _ := exec.Command("git", "-C", repo, "ls-files", "-ci", "--exclude-standard", "-z").Output()
	files := strings.Split(strings.TrimRight(string(tracked), "\x00"), "\x00")
	if len(files) > 0 && files[0] != "" {
		for i := 0; i < len(files); i += 500 {
			exec.Command("git", append([]string{"-C", repo, "rm", "--cached", "-q", "--ignore-unmatch", "--"}, files[i:min(i+500, len(files))]...)...).Run()
		}
		log.Log("gitignore: untracked %d committed build/debug files (history keeps them)", len(files))
	}
	if len(add) > 0 || (len(files) > 0 && files[0] != "") {
		exec.Command("git", "-C", repo, "commit", "-q", "-m", "openloop: ignore build output and debug files").Run()
	}
}

var (
	checkFileRe = regexp.MustCompile(`[\w./-]+\.(?:sh|py|js|mjs|cjs|ts)\b`)
	checkPortRe = regexp.MustCompile(`(?i)(?:port\w*[^\w+]{0,8}|(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\])?:)([1-9]\d{3,4})\b`)
	portPlusRe  = regexp.MustCompile(`(?i)port\w*\}?\s*\+\s*(\d{1,5})`)
	checkTempRe = regexp.MustCompile(`/tmp/[\w./-]+`)
	checkServes = regexp.MustCompile(`(?i)\b(?:serve|server|listen|port)\b`)
)

const checkTextMax = 4 << 20

// checkText is a check's command with the scripts of the repo it runs, and those they run.
func checkText(repo, cmd string) string {
	text, read := cmd, map[string]bool{}
	for more := cmd; more != ""; {
		next := ""
		for _, f := range checkFileRe.FindAllString(more, -1) {
			if f = filepath.Clean(f); read[f] || !filepath.IsLocal(f) {
				continue
			}
			read[f] = true
			// a session writes these files: no link or FIFO is followed, and the whole stays small
			if b, ok := readRegularIn(repo, filepath.Dir(f), filepath.Base(f)); ok && len(text)+len(next)+len(b) <= checkTextMax {
				next += string(b) + "\n"
			}
		}
		text, more = text+"\n"+next, next
	}
	return text
}

// sharedThings: the ports and temp files a check names, in its command and in the scripts of the repo it runs, sorted.
// One that seems to start a server but names no port takes turns with others like it.
func sharedThings(repo, cmd string) []string {
	text := checkText(repo, cmd)
	var ports []int
	for _, m := range checkPortRe.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.Atoi(m[1])
		ports = append(ports, n)
	}
	named := len(ports)
	for _, m := range portPlusRe.FindAllStringSubmatch(text, -1) {
		d, _ := strconv.Atoi(m[1])
		for _, p := range ports[:named] {
			ports = append(ports, p+d)
		}
	}
	var out []string
	for _, p := range ports {
		out = append(out, fmt.Sprintf("port %d", p))
	}
	if named == 0 && checkServes.MatchString(text) {
		out = append(out, "a server")
	}
	for _, f := range checkTempRe.FindAllString(text, -1) {
		if f = strings.TrimRight(f, "./"); filepath.Ext(f) != "" && !strings.Contains(f, "node_modules") {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// parallelPasses runs checks OPENLOOP_GATE_JOBS at a time (unset or 1: none, the gate stays serial) and returns the
// ones that passed, recorded like any run. A check that fails here is not recorded: the caller re-runs it alone, so
// two checks that collide (a port, a temp file, CPU-bound timing) cost a retry, never a verdict. Release-tag checks
// stay serial (the temporary tag is repo state). qwen8080's DONE gate ran 214 checks one by one for 50+ min at load 0.9
// on 8 cores (2026-12-21). Two checks that name the same port or temp file (sharedThings) take turns: one could pass
// against the other's server. ponytail: opt-in per project, as a port a script works out itself stays unseen.
func parallelPasses(repo, head string, cs []check, taggedFirst map[string]bool) map[string]bool {
	jobs, _ := strconv.Atoi(os.Getenv("OPENLOOP_GATE_JOBS"))
	passed := map[string]bool{}
	if jobs <= 1 {
		return passed
	}
	var mu sync.Mutex
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	turn := map[string]*sync.Mutex{}
	for _, c := range cs {
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(c.Name+"\x00"+c.Cmd)))
		if taggedFirst[key] {
			continue
		}
		var turns []*sync.Mutex
		for _, s := range sharedThings(repo, c.Cmd) { // sorted, so no two checks wait for each other
			if turn[s] == nil {
				turn[s] = &sync.Mutex{}
			}
			turns = append(turns, turn[s])
		}
		wg.Add(1)
		go func(c check, key string) {
			defer wg.Done()
			for _, m := range turns {
				m.Lock()
				defer m.Unlock()
			}
			sem <- struct{}{} // last: who waits for a turn holds no place
			defer func() { <-sem }()
			t := time.Now()
			ok, out := runCheckOut(repo, c.Cmd)
			if !ok {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			appendCheckRun(repo, checkRun{Check: c.Name, Commit: head, CommandKey: key, Time: time.Now().Unix(), Secs: int64(time.Since(t).Seconds()), Pass: true, Metric: parseMetric(out), Tail: redact.Redact(out)})
			passed[c.Name+"\x00"+c.Cmd] = true
		}(c, key)
	}
	wg.Wait()
	return passed
}
