package assistant

import "testing"

func TestAMessageLinkOpensThePageFromThatMessage(t *testing.T) {
	if got, want := MessageURL("a1b2", "m 9"), "/assistants/a1b2?from=m+9#message-m%209"; got != want {
		t.Fatalf("want %q, got %q", want, got)
	}
}
