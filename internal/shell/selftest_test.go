package shell

import (
	"strings"
	"testing"
)

// TestSelfTestNamesItsChecks checks that a misspelled check is refused rather
// than silently answering ok: the installer and update verifications read the
// answer, so every check this build has must be named in the refusal.
func TestSelfTestNamesItsChecks(t *testing.T) {
	err := SelfTest("ghosty")
	if err == nil {
		t.Fatal("a misspelled check answered ok")
	}
	for _, name := range []string{"ghostty", "exec", "version", "update"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the refusal is %q, want it to name %q", err, name)
		}
	}
}
