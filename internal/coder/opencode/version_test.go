package opencode

import "testing"

func TestAnOpencodeBelowTheMinimumIsRefusedWithBothVersions(t *testing.T) {
	want := "OpenCode 1.19.0 is too old. The cockpit needs 2.6.4 or newer. Update OpenCode and restart the cockpit."
	if got := tooOld("1.19.0\n"); got != want {
		t.Fatalf("want %q, got %q", want, got)
	}
	for printed, old := range map[string]bool{
		"opencode v2.6.4\n": false, "opencode v2.10.0": false, "3.0.0": false, "local": false, "": false,
		"opencode v2.6.3": true, "0.14.7": true,
	} {
		if got := tooOld(printed) != ""; got != old {
			t.Fatalf("%q: too old = %v, want %v", printed, got, old)
		}
	}
}
