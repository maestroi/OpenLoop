// Package scratch prunes our own stale entries from /tmp: sessions never delete what they park there.
package scratch

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

// MaxAge: sessions keep builds, traces and QA copies in /tmp and /tmp/opencode and never delete them; on the VM
// they filled the 99 GB disk overnight and every session after failed with "no space left on device" (2026-12-17).
const MaxAge = 24 * time.Hour

// Age is MaxAge, or 3h once less than 20% of /tmp's disk is free: run K made ~24 GB in under a day.
// ponytail: a session parking work for longer than 3h on a near-full disk loses it; the disk filling loses everything.
func Age(dir string) time.Duration {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) == nil && st.Blocks > 0 && st.Bavail*5 < st.Blocks {
		return 3 * time.Hour
	}
	return MaxAge
}

// Prune removes our own entries directly under each dir that were not touched for maxAge. Sessions share
// /tmp/opencode on purpose (one parks work there for the next), so a day-old entry, not a session's own, is the cut.
// An entry is idle only when nothing inside it changed either: an active build rewrites files deep in a tree whose
// top-level dir keeps an old mtime, and a top-level check deleted it mid-build (engineering review OL-13).
func Prune(maxAge time.Duration, dirs ...string) {
	uid := uint32(os.Getuid())
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			info, err := os.Lstat(p)
			if err != nil || slices.Contains(dirs, p) || maxAge >= MaxAge && installed(p) || touchedWithin(p, maxAge) {
				continue
			}
			if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid == uid {
				os.RemoveAll(p)
			}
		}
	}
}

// installed: tools a session put here for checks to use (npm packages, a Python venv) are read daily and never written, so
// their age says nothing: OpenEmergence's browser checks lost playwright to the cut (2026-12-24). A project's own copy, with
// its node_modules, is no such thing. On a nearly full disk they go too.
func installed(p string) bool {
	has := func(n string) bool { _, err := os.Lstat(filepath.Join(p, n)); return err == nil }
	return !has(".git") && (filepath.Base(p) == "node_modules" || has("node_modules") || has("pyvenv.cfg"))
}

// touchedWithin reports whether p or anything under it (symlinks not followed) was modified within d. It stops at the
// first recent entry, so a live tree costs little; an unreadable entry counts as recent, so it is never removed.
func touchedWithin(p string, d time.Duration) bool {
	recent := false
	filepath.WalkDir(p, func(_ string, e os.DirEntry, err error) error {
		if err != nil {
			recent = true
			return filepath.SkipAll
		}
		if info, err := e.Info(); err != nil || time.Since(info.ModTime()) < d {
			recent = true
			return filepath.SkipAll
		}
		return nil
	})
	return recent
}
