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
// ponytail: top-level mtime only; a dir whose files change but whose entries never do looks idle. Walk it if that bites.
func Prune(maxAge time.Duration, dirs ...string) {
	uid := uint32(os.Getuid())
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			info, err := os.Lstat(p)
			if err != nil || time.Since(info.ModTime()) < maxAge || slices.Contains(dirs, p) {
				continue
			}
			if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid == uid {
				os.RemoveAll(p)
			}
		}
	}
}
