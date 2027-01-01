package app

import (
	"strings"
	"testing"
)

func TestVerifyFaultNamesTheFailedTests(t *testing.T) {
	noise := strings.Repeat("    zz_test.go:35: feed\n", 500)
	key, text := verifyFault("--- FAIL: TestB (0.42s)\n    --- FAIL: TestB/one (0.00s)\n--- FAIL: TestA (1.00s)\nFAIL\n" + noise + "PASS\n")
	if key != "verify TestA TestB TestB/one" || !strings.Contains(firstLine(text), "TestA, TestB, TestB/one") {
		t.Errorf("key %q, text %q", key, firstLine(text))
	}
	if again, _ := verifyFault("--- FAIL: TestA (9.00s)\n--- FAIL: TestB (3s)\n    --- FAIL: TestB/one (1s)\n"); again != key {
		t.Errorf("the same tests give another key: %q", again)
	}
	if key, _ := verifyFault("gofmt: a.go"); key != "verify" {
		t.Errorf("without a failed test: %q", key)
	}
}
