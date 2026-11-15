//nolint:testpackage // checkGHAuthCmd is unexported; see ROADMAP.md
package app

import (
	"strings"
	"testing"
)

func TestCheckGHAuthCmd_ReportsMissingGH(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	msg, ok := checkGHAuthCmd()().(GHAuthCheckedMsg)
	if !ok {
		t.Fatalf("checkGHAuthCmd returned %T, want GHAuthCheckedMsg", msg)
	}
	if !strings.Contains(msg.Message, "Install gh") {
		t.Errorf("message = %q, want it to lead with installing gh", msg.Message)
	}
}
