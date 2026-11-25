package shell

import (
	"strings"
	"testing"
)

// TestSelfTestNamesItsChecks checks that a misspelled check is refused rather
// than silently answering ok: the installer verification reads the answer.
func TestSelfTestNamesItsChecks(t *testing.T) {
	err := SelfTest("ghosty")
	if err == nil {
		t.Fatal("a misspelled check answered ok")
	}
	if !strings.Contains(err.Error(), "ghostty or exec") {
		t.Errorf("the refusal is %q, want it to name the checks", err)
	}
}
