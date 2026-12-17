package app

import (
	"fmt"
	"io/fs"
	"openloop/internal/logx"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// ---- evidence: files sessions drop in .git/openloop-evidence/ (png, ppm, txt): check frames at the top level,
// a [ux] tester's numbered screenshots in ux/<session>/. goals/ holds the goals before this one. ----

// Up to two folder levels; a folder never starts with a dot, so "." and ".." cannot pass.
var evidenceNameRe = regexp.MustCompile(`^(?:[A-Za-z0-9_-][A-Za-z0-9._-]{0,59}/){0,2}[A-Za-z0-9._-]{1,60}\.(png|ppm|txt)$`)

type evidenceFile struct {
	Name, Text, Age string
	Image           bool
	Mod             time.Time `json:"-"`
}

const (
	evidenceTextMax  = 256 << 10 // a text file above this is cut to its last evidenceTextKeep bytes
	evidenceTextKeep = 64 << 10
	evidenceDirMax   = 10 << 20 // a folder above this loses its oldest files
)

func evidenceRoot(repo string) string { return gitSub(repo, "openloop-evidence") }

// walkEvidence visits the current goal's files (not goals/) with their slash-separated names.
func walkEvidence(repo string, fn func(name string, fi fs.FileInfo)) {
	root := evidenceRoot(repo)
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if rel == "goals" {
				return filepath.SkipDir
			}
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
			fn(filepath.ToSlash(rel), fi)
		}
		return nil
	})
}

func listEvidence(repo string) []evidenceFile {
	var out []evidenceFile
	walkEvidence(repo, func(name string, fi fs.FileInfo) {
		if !evidenceNameRe.MatchString(name) {
			return
		}
		f := evidenceFile{Name: name, Image: !strings.HasSuffix(name, ".txt"), Age: time.Since(fi.ModTime()).Round(time.Minute).String(), Mod: fi.ModTime()}
		if !f.Image {
			f.Text = readTail(filepath.Join(evidenceRoot(repo), name), 1500)
		}
		out = append(out, f)
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// evidencePath resolves a requested name to a file inside the evidence folder, or "" when it is not one.
func evidencePath(repo, name string) string {
	if !evidenceNameRe.MatchString(name) {
		return ""
	}
	root, err := filepath.EvalSymlinks(evidenceRoot(repo))
	if err != nil {
		return ""
	}
	p := filepath.Join(root, filepath.FromSlash(name))
	dir, err := filepath.EvalSymlinks(filepath.Dir(p)) // a linked folder could point anywhere the service user can read
	if err != nil || (dir != root && !strings.HasPrefix(dir, root+string(filepath.Separator))) {
		return ""
	}
	return p
}

var termCodeRe = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[()][0-9A-Za-z]|[=>78])`)

// trimEvidence keeps the evidence folder small, between items: a text file over 256 KB (raw terminal recordings
// are megabytes of escape codes) keeps its readable last 64 KB; any other file over 256 KB that is not a picture
// goes; a folder over 10 MB loses its oldest files. It also covers goals/, the goals before this one.
func trimEvidence(repo string, log *logx.Logger) {
	root := evidenceRoot(repo)
	type file struct {
		p    string
		size int64
		mod  time.Time
	}
	dirs := map[string][]file{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		size := fi.Size()
		if size > evidenceTextMax {
			switch strings.ToLower(filepath.Ext(p)) {
			case ".png", ".ppm":
			case ".txt":
				b, err := os.ReadFile(p)
				if err != nil {
					return nil
				}
				t := strings.ReplaceAll(termCodeRe.ReplaceAllString(string(b), ""), "\r", "")
				if len(t) > evidenceTextKeep {
					t = t[len(t)-evidenceTextKeep:]
					if i := strings.IndexByte(t, '\n'); i >= 0 { // start on a whole line, not mid-character
						t = t[i+1:]
					}
				}
				t = fmt.Sprintf("[openloop: cut from %d bytes to the last %d, escape codes removed]\n", size, len(t)) + t
				if os.WriteFile(p, []byte(t), fi.Mode().Perm()) == nil {
					os.Chtimes(p, fi.ModTime(), fi.ModTime()) // keep its age: earlier-goal evidence stays earlier
					size = int64(len(t))
				}
			default:
				os.Remove(p)
				return nil
			}
		}
		dirs[filepath.Dir(p)] = append(dirs[filepath.Dir(p)], file{p, size, fi.ModTime()})
		return nil
	})
	for dir, fs := range dirs {
		var total int64
		for _, f := range fs {
			total += f.size
		}
		if total <= evidenceDirMax {
			continue
		}
		sort.Slice(fs, func(i, j int) bool { return fs[i].mod.Before(fs[j].mod) })
		n := 0
		for _, f := range fs {
			if total <= evidenceDirMax {
				break
			}
			if os.Remove(f.p) == nil {
				total -= f.size
				n++
			}
		}
		if log != nil {
			log.Log("evidence: %s was over %d MB; removed its %d oldest files", dir, evidenceDirMax>>20, n)
		}
	}
}

// openMilestone is the first unchecked PLAN.md item's milestone (`- [ ] M6 ...`), or "".
func openMilestone(repo string) string {
	b, _ := os.ReadFile(filepath.Join(repo, "PLAN.md"))
	for _, l := range strings.Split(string(b), "\n") {
		if m := openMilestoneRe.FindStringSubmatch(l); m != nil {
			return m[1]
		}
	}
	return ""
}

var openMilestoneRe = regexp.MustCompile(`^\s*- \[ \]\s+\**(M\d+)\b`)

// uxEvidenceDir is the folder a [ux] session saves its screenshots in, relative to the evidence folder:
// ux/<milestone>-<MMDD-HHMM>-<a few words of the item>, the milestone being the one open in PLAN.md.
func uxEvidenceDir(repo, line string, now time.Time) string {
	words := strings.Fields(checkSlugWords(line))
	if len(words) > 5 {
		words = words[:5]
	}
	dir := now.Format("0102-1504") + "-" + strings.Join(words, "-")
	if m := openMilestone(repo); m != "" {
		dir = m + "-" + dir
	}
	return "ux/" + dir
}

var notWordRe = regexp.MustCompile(`[^A-Za-z0-9]+`)

func checkSlugWords(line string) string {
	line = roleRe.ReplaceAllString(line, "")
	if i := strings.Index(line, "(check:"); i >= 0 {
		line = line[:i]
	}
	return notWordRe.ReplaceAllString(line, " ")
}
