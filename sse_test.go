package main

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSSEStreamsLogAndNow(t *testing.T) {
	oldPoll, oldPID := ssePoll, loopPIDOf
	ssePoll, loopPIDOf = 20*time.Millisecond, func(string) int { return 4242 }
	defer func() { ssePoll, loopPIDOf = oldPoll, oldPID }()
	d := apiRepo(t)
	srv := httptest.NewServer(serveHandler([]string{d}, "tok"))
	defer srv.Close()

	if r, _ := http.Get(srv.URL + "/api/projects/x/events"); r.StatusCode != 401 {
		t.Fatalf("no cookie: %d", r.StatusCode)
	}
	base := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/projects/x/events", nil)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("%v %+v", err, resp)
	}
	got := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		ev := ""
		for sc.Scan() {
			l := sc.Text()
			if strings.HasPrefix(l, "event: ") {
				ev = l[7:]
			} else if strings.HasPrefix(l, "data: ") {
				got <- ev + " " + l[6:]
			}
		}
		close(got)
	}()
	time.Sleep(100 * time.Millisecond) // let the stream take its baseline
	f, _ := os.OpenFile(d+"/openloop.log", os.O_APPEND|os.O_WRONLY, 0644)
	f.WriteString("[2026-12-10T11:00:00] green: 9.9 shiny new thing\n")
	f.Close()
	writeLive(d, liveState{Role: "increment", Increment: "9.9 shiny", Started: time.Now().Unix(), Updated: time.Now().Unix(), Steps: 7})
	var sawLog, sawNow, sawTimeline bool
	deadline := time.After(2 * time.Second)
	for !(sawLog && sawNow && sawTimeline) {
		select {
		case m := <-got:
			sawLog = sawLog || (strings.HasPrefix(m, "log ") && strings.Contains(m, "9.9 shiny new thing"))
			sawNow = sawNow || (strings.HasPrefix(m, "now ") && strings.Contains(m, `"steps":7`))
			sawTimeline = sawTimeline || (strings.HasPrefix(m, "timeline ") && strings.Contains(m, "shiny new thing"))
		case <-deadline:
			t.Fatalf("log %v now %v timeline %v", sawLog, sawNow, sawTimeline)
		}
	}
	cancel()
	resp.Body.Close()
	for i := 0; i < 50 && runtime.NumGoroutine() > base; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > base {
		t.Fatalf("goroutines: %d > %d", n, base)
	}
}
