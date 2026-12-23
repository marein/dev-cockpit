package render

import (
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/pluginhost"
)

// A message written in Slack names its sender with the Slack mark in place
// of You, in its head and in its answered row, with the place beside the
// time where the thread has room and the whole line in its title, all
// escaped. A message typed on the page keeps You and shows none of it.
func TestASlackMessageNamesItsSenderAndPlaceInItsHead(t *testing.T) {
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", pluginhost.NewSet(nil, nil), nil)
	bubble := func(view ChatMessageView) string {
		var b strings.Builder
		if err := tmpl.ExecuteTemplate(&b, "chat_message.gohtml", ChatMessageData{Message: view}); err != nil {
			t.Fatalf("render: %v", err)
		}
		return b.String()
	}
	from := &ChatFromView{Label: "Slack", Place: "#general", Author: `Anna <b>`, Line: `From Slack, #general, by Anna <b>`, Icon: "ti-brand-slack"}
	for name, view := range map[string]ChatMessageView{
		"head":         {ID: "u1", User: true, Author: "You", Time: "2026-12-18T10:00:00Z", From: from},
		"answered row": {ID: "u2", User: true, Answered: true, Author: "You", Time: "2026-12-18T10:00:00Z", From: from},
	} {
		got := bubble(view)
		for _, want := range []string{`<dc-message-from class="d-inline-flex`, `data-from-label="Slack"`, `title="From Slack, #general, by Anna &lt;b&gt;"`, `<i class="ti ti-brand-slack`, `<span class="text-truncate">Anna &lt;b&gt;</span>`, `data-assistant-from-place>`, "#general</span>"} {
			if !strings.Contains(got, want) {
				t.Fatalf("the %s lacks %q: %s", name, want, got)
			}
		}
		if strings.Contains(got, ">You<") || strings.Contains(got, "flex-wrap") {
			t.Fatalf("the %s shows You or wraps: %s", name, got)
		}
	}
	if got := bubble(ChatMessageView{ID: "u4", User: true, Author: "You", Time: "2026-12-18T10:00:00Z", From: from}); strings.Contains(got, "data-from-voice") || strings.Contains(got, "ti-microphone") {
		t.Fatalf("a written message wears the voice mark: %s", got)
	}
	guest := bubble(ChatMessageView{ID: "u6", User: true, Author: "You", Time: "2026-12-18T10:00:00Z", From: &ChatFromView{Label: "a shared link", Author: "Anna", Line: "From a shared link, by Anna", Icon: "ti-share"}})
	if !strings.Contains(guest, `<i class="ti ti-share`) || !strings.Contains(guest, `<span class="text-truncate">Anna</span>`) || strings.Contains(guest, "data-assistant-from-place") || strings.Contains(guest, ">You<") {
		t.Fatalf("a guest's message reads %s", guest)
	}
	spoken := *from
	spoken.Voice = true
	if got := bubble(ChatMessageView{ID: "u5", User: true, Author: "You", Time: "2026-12-18T10:00:00Z", From: &spoken}); !strings.Contains(got, " data-from-voice>") || !strings.Contains(got, `<i class="ti ti-microphone`) {
		t.Fatalf("a transcribed voice message lacks its mark: %s", got)
	}
	plain := bubble(ChatMessageView{ID: "u3", User: true, Answered: true, Author: "You", Time: "2026-12-18T10:00:00Z"})
	if !strings.Contains(plain, `<span class="fw-medium">You</span>`) || strings.Contains(plain, "data-assistant-from") || !strings.Contains(plain, "flex-wrap") {
		t.Fatalf("a message typed on the page reads %s", plain)
	}
}
