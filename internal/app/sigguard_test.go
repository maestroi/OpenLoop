package app

import "testing"

func TestBoundScopes(t *testing.T) {
	show := "Id=run-u1.scope\nBindsTo=openloop@qwen8080.service\n\nId=run-u2.scope\nBindsTo=openloop@openemergence.service\n\nId=run-u3.scope\nBindsTo=\n"
	if got := boundScopes(show, "openloop@qwen8080.service"); len(got) != 1 || got[0] != "run-u1.scope" {
		t.Fatal(got)
	}
}

func TestSessionScopeOutsideScope(t *testing.T) {
	if s := sessionScope(1 << 30); s != "" { // no such pid
		t.Fatal(s)
	}
}

func TestSessionScopeNames(t *testing.T) {
	for name, want := range map[string]bool{"run-u12.scope": true, "run-r189c52c48e334d57b6325fb8429d68a5.scope": true, "init.scope": false, "app-org.chromium.Chromium-1209310.scope": false, "openloop@x.service": false} {
		if sessionScopeRe.MatchString(name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}
