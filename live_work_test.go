package main

import "testing"

func TestLiveWorkShowsAndClears(t *testing.T) {
	repo, _ := gitRepo(t)
	stop := liveWork(repo, "done gate", "checks")
	ls, ok := readLive(repo)
	if !ok || ls.Role != "done gate" || ls.Increment != "checks" {
		t.Fatalf("live %+v ok=%v", ls, ok)
	}
	stop()
	if _, ok := readLive(repo); ok {
		t.Fatal("live card not cleared")
	}
}
