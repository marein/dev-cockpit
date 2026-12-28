package render

import (
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/markdown"
)

// renderAssistantCtx executes the real assistant list column.
func renderAssistantCtx(t *testing.T, data AssistantCtxData) string {
	t.Helper()
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	var out strings.Builder
	if err := tmpl.ExecuteTemplate(&out, "assistant_ctx.gohtml", data); err != nil {
		t.Fatalf("render assistant column: %v", err)
	}
	return out.String()
}

func assistantCtxData(cards ...AssistantCard) AssistantCtxData {
	return AssistantCtxData{
		Page:       Page{Title: "Assistant"},
		Path:       "/assistants/" + cards[0].ID,
		Assistants: cards,
		ActiveID:   cards[0].ID,
		Available:  true,
		Coders:     []AssistantCoderOption{{ID: "claude", Label: "Claude"}},
		PostURL:    "/assistants/new",
		IDPrefix:   "test",
	}
}

// Working is not a fault: while the turn runs the row shows the ring around
// the assistant's own round icon, pinned to the moment the turn started, and
// says nothing about an unfinished turn.
func TestAnsweringAssistantRunsTheRingWithoutTheBadge(t *testing.T) {
	out := renderAssistantCtx(t, assistantCtxData(
		AssistantCard{ID: "c1", Title: "Live one", URL: "/assistants/c1", Running: 1760443200123},
		AssistantCard{ID: "c2", Title: "Other one", URL: "/assistants/c2"},
	))
	if !strings.Contains(out, `dc-term-icon assistant working" data-working-since="1760443200123"`) {
		t.Fatal("the answering row does not run the ring from the start of its turn")
	}
	if strings.Count(out, "data-working-since") != 1 {
		t.Fatal("the idle row carries a start")
	}
	if strings.Contains(out, "Unfinished") {
		t.Fatal("a running turn is shown as unfinished")
	}
}

// A turn that stopped before it was done is the only thing the badge stands
// for, and such a row never runs the ring next to it.
func TestUnfinishedAssistantWearsTheBadgeWithoutTheRing(t *testing.T) {
	out := renderAssistantCtx(t, assistantCtxData(
		AssistantCard{ID: "c1", Title: "Live one", URL: "/assistants/c1"},
		AssistantCard{ID: "c2", Title: "Other one", URL: "/assistants/c2", Unfinished: true},
	))
	if !strings.Contains(out, "Unfinished") {
		t.Fatal("the stopped row does not wear the badge")
	}
	if strings.Contains(out, "assistant working") {
		t.Fatal("a row that is not running still runs the ring")
	}
}

// Every assistant is a row of its own, all of them live: what the column says
// about one of them is what it holds and what it is doing, never that it is
// the current one or an earlier one. The rows stand marked as the whole list,
// the one a device drops the remembered asides of gone assistants by.
func TestTheColumnListsEveryAssistantWithWhatItHolds(t *testing.T) {
	out := renderAssistantCtx(t, assistantCtxData(
		AssistantCard{ID: "c1", Title: "Release work", URL: "/assistants/c1", OpenJobs: 2},
		AssistantCard{ID: "c2", Title: "Side quest", URL: "/assistants/c2", News: true},
	))
	for _, want := range []string{"Release work", "Side quest", `data-assistant-instance="c1"`, `data-assistant-instance="c2"`, "data-assistant-living"} {
		if !strings.Contains(out, want) {
			t.Fatalf("want %q in the column", want)
		}
	}
	if !strings.Contains(out, "ti-steering-wheel") {
		t.Fatal("want the open jobs on the row that holds them")
	}
	if !strings.Contains(out, "dc-term-icon assistant news") {
		t.Fatal("want the news mark on the row that has it")
	}
	for _, gone := range []string{"Earlier", "Current"} {
		if strings.Contains(out, gone) {
			t.Fatalf("the column still splits the assistants into %q", gone)
		}
	}
}

// renderAssistantMessage executes the real message fragment.
func renderAssistantMessage(t *testing.T, view AssistantMessageView) string {
	t.Helper()
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	var out strings.Builder
	if err := tmpl.ExecuteTemplate(&out, "assistant_message.gohtml", AssistantMessageData{Message: view}); err != nil {
		t.Fatalf("render message: %v", err)
	}
	return out.String()
}

// A picture carries its size twice: as the attributes that hold its box open
// while it loads, and as the ratio the stylesheet turns the height cap into a
// width with. The custom property has to survive the CSS context of the
// template escaper, which is what this pins.
func TestAssistantImageCarriesItsSizeAndItsRatio(t *testing.T) {
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You",
		Attachments: []AssistantAttachmentView{{Name: "shot.png", URL: "/media/shot.png", Media: "image", Width: 1206, Height: 2622}},
	})
	for _, want := range []string{`width="1206"`, `height="2622"`, `style="--dc-media-ratio:1206/2622"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("want %s in %q", want, out)
		}
	}
}

// A clip holds its box the same way: without it the player stands at the
// browser's default size until the file's header arrives, and then grows.
func TestAssistantVideoCarriesItsSizeAndItsRatio(t *testing.T) {
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You",
		Attachments: []AssistantAttachmentView{{Name: "clip.mov", URL: "/media/clip.mov", Media: "video", Width: 1080, Height: 1920}},
	})
	for _, want := range []string{`<video src="/media/clip.mov"`, `width="1080"`, `height="1920"`, `style="--dc-media-ratio:1080/1920"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("want %s in %q", want, out)
		}
	}
}

// An attached clip has the control that opens it in the viewer right after
// it, the markup an answer's clip has. A recording has none.
func TestAssistantVideoHasItsViewControl(t *testing.T) {
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You",
		Attachments: []AssistantAttachmentView{
			{Name: "clip.mov", URL: "/media/clip.mov", Media: "video", Width: 1080, Height: 1920},
			{Name: "tune.mp3", URL: "/media/tune.mp3", Media: "audio"},
		},
	})
	if !strings.Contains(out, `data-assistant-file="clip.mov"></video>`+markdown.ClipViewControl) || strings.Count(out, "data-lightbox-clip") != 1 {
		t.Fatalf("want the clip, and it alone, followed by its control in %q", out)
	}
}

func TestAssistantFileHasItsOpenControl(t *testing.T) {
	open := markdown.FileOpen{Path: "user-upload/notes.txt", URL: "/editor"}
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You",
		Attachments: []AssistantAttachmentView{
			{Name: "notes.txt", URL: "/media/notes.txt", Media: "file", Open: open},
			{Name: "was.txt", URL: "/media/was.txt", Media: "file", Gone: `user-upload/"was".txt`},
		},
	})
	for _, want := range []string{"</a>" + open.Control(), `data-assistant-file="was.txt" data-chat-file-gone="user-upload/&#34;was&#34;.txt">`} {
		if strings.Count(out, want) != 1 {
			t.Fatalf("want %s once in %q", want, out)
		}
	}
	if strings.Count(out, "data-chat-file-open") != 1 {
		t.Fatalf("a file that is gone got a control in %q", out)
	}
}

// A picture nobody could measure says nothing: no attributes, no ratio, no
// invented box. Width and height stay auto, and a browser keeps the ratio of
// such an image by itself.
func TestAssistantImageWithoutASizeSaysNothing(t *testing.T) {
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You",
		Attachments: []AssistantAttachmentView{{Name: "shot.webp", URL: "/media/shot.webp", Media: "image"}},
	})
	for _, unwanted := range []string{"width=", "height=", "--dc-media-ratio"} {
		if strings.Contains(out, unwanted) {
			t.Fatalf("unexpected %s in %q", unwanted, out)
		}
	}
}

// The header over a pushed answer holds one line, so a trigger the user named
// stands there under that name, and without a name the event that fired it
// stands there instead. Under that line stands the answer and nothing else:
// that it was answered unasked is what the icon and the name say already, the
// occasion is the headline itself, and the task is what the user wrote on the
// trigger, which is where it is read.
func TestAPushedAnswerReadsByItsHeadlineAndHoldsNothingButTheAnswer(t *testing.T) {
	const answer = "<p>It is done.</p>"
	named := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", Auto: true, Author: "Cockpit", Time: "2026-09-20T10:00:00Z", HTML: answer,
		Origin: &AssistantNoteView{Source: "event", Headline: "nightly readme"},
	})
	if !strings.Contains(named, `data-assistant-note-headline>nightly readme<`) {
		t.Fatalf("want the name as the header's one line, got %q", named)
	}

	bare := renderAssistantMessage(t, AssistantMessageView{
		ID: "m2", Auto: true, Author: "Cockpit", Time: "2026-09-20T10:00:00Z", HTML: answer,
		Origin: &AssistantNoteView{Source: "event", Headline: "Job done: readme-task in dev-cockpit"},
	})
	if !strings.Contains(bare, `data-assistant-note-headline>Job done: readme-task in dev-cockpit<`) {
		t.Fatalf("want the event as the header of a trigger nobody named, got %q", bare)
	}

	for name, out := range map[string]string{"the named one": named, "the bare one": bare} {
		for _, unwanted := range []string{"answered without you", "Event:", "Task:", "events in one window", "data-assistant-origin-task"} {
			if strings.Contains(out, unwanted) {
				t.Fatalf("%s carries %q beside the answer: %q", name, unwanted, out)
			}
		}
		if !strings.Contains(out, answer) {
			t.Fatalf("%s lost the answer itself: %q", name, out)
		}
	}
}

// A check's report and a pushed answer are the two messages nobody asked for,
// and they read the same way: a header that carries no switch, one control
// under it that is the chevron and the preview together, and the whole text
// folded below it, closed unless its kind's switch opens it. Two shapes for
// the same kind of message is what this pins away: the switch stood on the
// right of one header and under the other, and one of the two arrived open.
func TestANoteAndAPushedAnswerFoldTheSameWay(t *testing.T) {
	report := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", Author: "Cockpit", Time: "2026-09-20T10:00:00Z", HTML: "<p>It is done.</p>",
		Note: &AssistantNoteView{
			Source: "check", Headline: "DONE: readme-task", Verdict: "done", Done: true,
			Preview: "It is done, the file is there.", Rest: true,
		},
	})
	pushed := renderAssistantMessage(t, AssistantMessageView{
		ID: "m2", Auto: true, Author: "Cockpit", Time: "2026-09-20T10:00:00Z", HTML: "<p>It is done.</p>",
		Origin: &AssistantNoteView{
			Source: "event", Headline: "nightly readme",
			Preview: "It is done, the file is there.", Rest: true,
		},
	})
	for name, out := range map[string]string{"the report": report, "the pushed answer": pushed} {
		if strings.Count(out, "data-assistant-note-fold") != 1 {
			t.Fatalf("%s does not carry exactly one fold control: %q", name, out)
		}
		if !strings.Contains(out, `data-assistant-note-preview>It is done, the file is there.<`) {
			t.Fatalf("%s does not show the preview beside the chevron: %q", name, out)
		}
		if !strings.Contains(out, `aria-expanded="false"`) || !strings.Contains(out, `class="collapse" id="note-`) {
			t.Fatalf("%s does not start folded: %q", name, out)
		}
		// The header is the badge, the headline and the time, and nothing that
		// toggles: the chevron is the preview's, and it is the only one.
		start := strings.Index(out, `class="d-flex align-items-center gap-2 mb-1"`)
		head := out[start : start+strings.Index(out[start:], "</div>")]
		if strings.Contains(head, `data-bs-toggle="collapse"`) {
			t.Fatalf("%s still switches from its header: %q", name, head)
		}
	}
}

// A pushed answer holds nothing but its answer, so a short one folds nothing:
// a fold with the whole text already in its preview is a control that opens
// onto what the reader is looking at. It is the report's own behaviour, which
// is what the two were pulled together on.
func TestAShortPushedAnswerFoldsNothing(t *testing.T) {
	for name, view := range map[string]AssistantMessageView{
		"the pushed answer": {
			ID: "m1", Auto: true, Author: "Cockpit", Time: "2026-09-20T10:00:00Z", HTML: "<p>AIRPORT</p>",
			Origin: &AssistantNoteView{Source: "event", Headline: "nightly readme", Preview: "AIRPORT"},
		},
		"the report": {
			ID: "m2", Author: "Cockpit", Time: "2026-09-20T10:00:00Z", HTML: "<p>AIRPORT</p>",
			Note: &AssistantNoteView{Source: "check", Headline: "DONE: readme-task", Verdict: "done", Done: true, Preview: "AIRPORT"},
		},
	} {
		out := renderAssistantMessage(t, view)
		if strings.Contains(out, "data-assistant-note-fold") {
			t.Fatalf("%s folds a text its preview holds whole: %q", name, out)
		}
		if strings.Contains(out, "data-assistant-note-rest") {
			t.Fatalf("%s hides its answer behind a collapse: %q", name, out)
		}
		if !strings.Contains(out, "<p>AIRPORT</p>") {
			t.Fatalf("%s lost its answer: %q", name, out)
		}
	}
}

// The speaker hangs on the audio URL alone, so it stands on a check's report
// like it stands on an answer: the three kinds of message the user did not
// write render the same button out of one template. It used to hang on the
// origin as well, which left a report with the audio behind it and no way to
// ask for it.
func TestTheSpeakerStandsOnEveryMessageThatCanBeSpoken(t *testing.T) {
	const audio = "/assistants/a1/messages/m1/audio"
	kinds := map[string]AssistantMessageView{
		"the report": {
			ID: "m1", Author: "Cockpit", AudioURL: audio, HTML: "<p>It is done.</p>",
			Note: &AssistantNoteView{Source: "check", Headline: "DONE: readme-task", Verdict: "done", Done: true},
		},
		"the pushed answer": {
			ID: "m1", Auto: true, Author: "Cockpit", AudioURL: audio, HTML: "<p>It is done.</p>",
			Origin: &AssistantNoteView{Source: "event", Headline: "nightly readme"},
		},
		"the answer": {ID: "m1", Author: "Claude", AudioURL: audio, HTML: "<p>It is done.</p>"},
	}
	button := ""
	for name, view := range kinds {
		out := renderAssistantMessage(t, view)
		start := strings.Index(out, "<button type=\"button\" class=\"btn btn-icon")
		if start < 0 {
			t.Fatalf("%s carries no speaker: %q", name, out)
		}
		one := out[start : start+strings.Index(out[start:], "</button>")]
		if !strings.Contains(one, `data-assistant-speak="`+audio+`"`) {
			t.Fatalf("%s does not speak its own audio: %q", name, one)
		}
		if button != "" && one != button {
			t.Fatalf("%s renders a different speaker: %q against %q", name, one, button)
		}
		button = one
	}

	// And a message without audio carries none: the button is the URL's.
	silent := renderAssistantMessage(t, AssistantMessageView{
		ID: "m2", Author: "Cockpit", HTML: "<p>It is done.</p>",
		Note: &AssistantNoteView{Source: "check", Headline: "DONE: readme-task", Verdict: "done", Done: true},
	})
	if strings.Contains(silent, "data-assistant-speak") {
		t.Fatalf("a message with no audio still offers a speaker: %q", silent)
	}
}

// The assistant's other working marks wear the start of their own run the same
// way: the switcher's rows, a steered coder while a check runs on it and a
// trigger while its reaction runs. An idle one wears neither the class nor a
// start.
func TestEveryAssistantMarkCarriesTheStartOfItsRun(t *testing.T) {
	tmpl := HTMLTemplate(func(p string) string { return p }, "test", "test", nil, nil)
	render := func(name string, data any) string {
		t.Helper()
		var out strings.Builder
		if err := tmpl.ExecuteTemplate(&out, name, data); err != nil {
			t.Fatalf("render %s: %v", name, err)
		}
		return out.String()
	}
	const since = 1760443200123
	for _, c := range []struct {
		name, html, busy, calm string
	}{
		{
			name: "the switcher's assistant rows",
			html: render("terminal_tabs.gohtml", Page{QuickNav: QuickNav{Assistants: []AssistantCard{
				{ID: "busy", Title: "busy", URL: "/assistants/busy", Running: since},
				{ID: "calm", Title: "calm", URL: "/assistants/calm"},
			}}}),
			busy: `data-tabs-assistant-instance="busy"`,
			calm: `data-tabs-assistant-instance="calm"`,
		},
		{
			name: "the coders tab",
			html: render("assistant_jobs_list.gohtml", AssistantData{Jobs: []AssistantJobView{
				{Terminal: "busy", State: "open", Open: true, Checking: since},
				{Terminal: "calm", State: "open", Open: true},
			}}),
			busy: `data-assistant-job="busy"`,
			calm: `data-assistant-job="calm"`,
		},
		{
			name: "the triggers",
			html: render("assistant_triggers_list.gohtml", AssistantTriggersData{Triggers: []AssistantTriggerView{
				{ID: "busy", State: "open", Open: true, Reacting: since},
				{ID: "calm", State: "open", Open: true},
			}}),
			busy: `data-assistant-trigger="busy"`,
			calm: `data-assistant-trigger="calm"`,
		},
	} {
		busy := iconAfter(t, c.html, c.busy)
		if !strings.Contains(busy, " working") || !strings.Contains(busy, `data-working-since="1760443200123"`) {
			t.Errorf("%s: a working mark without the start of its run: %s", c.name, busy)
		}
		if calm := iconAfter(t, c.html, c.calm); strings.Contains(calm, "working") {
			t.Errorf("%s: an idle mark carries the working class or a start: %s", c.name, calm)
		}
	}
}

// iconAfter answers the opening tag of the first status icon behind anchor.
func iconAfter(t *testing.T, html, anchor string) string {
	t.Helper()
	at := strings.Index(html, anchor)
	if at < 0 {
		t.Fatalf("%s is not rendered", anchor)
	}
	rest := html[at:]
	icon := strings.Index(rest, "dc-term-icon")
	if icon < 0 {
		t.Fatalf("no icon behind %s", anchor)
	}
	start := strings.LastIndex(rest[:icon], "<span")
	return rest[start : icon+strings.Index(rest[icon:], ">")+1]
}

// A job's icon is its coder's terminal icon, glyph, news and turn included,
// with what the job alone knows on top: purple while it is open, a check's
// stroke, red where it closed blocked or expired also while the coder runs,
// else green while the session runs and grey once it stopped. The word names
// the job and, where the colour is the session's, the session. A card's row
// draws the very same icon.
func TestAJobsIconIsItsCodersOwn(t *testing.T) {
	const since = 1760443200123
	for _, c := range []struct {
		name, class, label string
		job                AssistantJobView
	}{
		{"open", "running steered", "Steering", AssistantJobView{State: "steering", Open: true, Running: true}},
		{"open, stopped", "steered", "Steering", AssistantJobView{State: "steering", Open: true}},
		{"open, turn", "running working steered", "Steering", AssistantJobView{State: "steering", Open: true, Running: true, Working: since}},
		{"checked", "running working steered", "Checking", AssistantJobView{State: "steering", Open: true, Running: true, Checking: since}},
		{"blocked, running", "running working text-danger", "Blocked", AssistantJobView{State: "blocked", Running: true, Working: since}},
		{"expired, stopped", "text-danger", "Expired", AssistantJobView{State: "expired", Stopped: true}},
		{"done, running", "running working", "Done, running", AssistantJobView{State: "done", Running: true, Working: since}},
		{"done, stopped", "", "Done, stopped", AssistantJobView{State: "done", Stopped: true}},
		{"released, running", "running", "Released, running", AssistantJobView{State: "stopped", Running: true}},
		{"news", "running news", "Done, running", AssistantJobView{State: "done", Running: true, News: true}},
	} {
		c.job.Terminal, c.job.Name, c.job.Coder, c.job.URL = "t1", "one", "claude", "/coders/t1"
		tab := renderPart(t, "assistant_jobs_list.gohtml", AssistantData{Jobs: []AssistantJobView{c.job}})
		icon := iconAfter(t, tab, `data-assistant-job="t1"`)
		class := strings.TrimSpace("dc-term-icon " + c.class)
		if !strings.HasPrefix(icon, `<span class="`+class+`" `) || !strings.Contains(icon, `data-notify-target="t1"`) ||
			!strings.Contains(icon, `data-assistant-job-state="`+c.job.State+`"`) || !strings.Contains(icon, `aria-label="`+c.label+`"`) {
			t.Errorf("%s: the icon reads %s, want class %q and label %q", c.name, icon, class, c.label)
		}
		glyph := tab[strings.Index(tab, icon)+len(icon):]
		if glyph = glyph[:strings.Index(glyph, "</span>")]; !strings.Contains(glyph, `class="coder-icon"`) || strings.Contains(glyph, "ti-steering-wheel") {
			t.Errorf("%s: the icon does not draw the coder: %s", c.name, glyph)
		}
		if held := strings.Contains(icon, `data-working-held="1760443200123"`); held != (c.job.Checking != 0) {
			t.Errorf("%s: the check's stroke is held %v: %s", c.name, held, icon)
		}
		card := renderPart(t, "assistant_projects_list.gohtml", AssistantProjectsData{Projects: []AssistantProjectCard{{Name: "app", Jobs: []AssistantJobView{c.job}}}})
		if got := iconAfter(t, card, `data-assistant-project-job="t1"`); got != icon {
			t.Errorf("%s: the card's icon %s is not the Coders tab's %s", c.name, got, icon)
		}
	}
}

func TestAPickedMessageCardRendersItsTextsAsText(t *testing.T) {
	hostile := `<img src=//evil.test/x onerror=alert(1)><a href="https://evil.test">x</a>`
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You", HTML: "Look here",
		Picked: &ChatPickedView{
			Picked: assistant.Picked{
				Title:    hostile,
				Address:  "evil.test/" + hostile,
				Viewport: "390×844",
				Chips:    []assistant.PickedChip{{Kind: "element", Text: hostile}, {Kind: "error", Text: "2 errors"}},
				Sections: []assistant.PickedSection{
					{Kind: "element", Title: "1. " + hostile, Rows: []assistant.PickedRow{{Term: "Selector", Value: hostile, Code: true}}, Blocks: []assistant.PickedBlock{{Label: "HTML", Text: hostile}}},
					{Kind: "log", Title: "2. Console error", Lines: []assistant.PickedLine{{Kind: "error", Text: hostile, Meta: "21:39:58"}}},
					{Kind: "image", Title: "3. Drawing", Picture: "drawing.png"},
					{Kind: "image", Title: "4. Drawing", Picture: "//evil.test/y.png"},
				},
			},
			Pictures: map[string]AssistantAttachmentView{"drawing.png": {Name: "drawing.png", URL: "/assistants/a/media/user-upload/drawing.png", Media: "image", Width: 640, Height: 400}},
			Copy:     "Look here\n\n## Picked in the Browser " + hostile,
		},
	})
	if strings.Contains(out, "<img src=//evil.test") || strings.Contains(out, `href="https://evil.test"`) || strings.Contains(out, `src="//evil.test`) {
		t.Fatalf("the card renders the page's markup: %s", out)
	}
	if n := strings.Count(out, "<img "); n != 1 || !strings.Contains(out, `<img src="/assistants/a/media/user-upload/drawing.png"`) {
		t.Fatalf("the card shows %d pictures: %s", n, out)
	}
	if strings.Count(out, "<a ") != 1 || !strings.Contains(out, `<a href="/assistants/a/media/user-upload/drawing.png" target="_blank" rel="noopener"><img src="/assistants/a/media/user-upload/drawing.png"`) {
		t.Fatalf("the card links more than its own picture: %s", out)
	}
	for _, want := range []string{
		`data-picked-fold`, `aria-expanded="false"`, `class="collapse" id="picked-m1"`,
		`&lt;img src=//evil.test/x onerror=alert(1)&gt;`, `390×844`, `data-picked-chip="error"`,
		`<template data-copy-source>Look here`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("want %s in %s", want, out)
		}
	}
}

func TestABrowserExtensionCardNamesItsToken(t *testing.T) {
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You", HTML: "Look here",
		Picked: &ChatPickedView{
			Picked: assistant.Picked{Title: "Shop", Address: "localhost:8095/cart", Chips: []assistant.PickedChip{{Kind: "element", Text: "button"}}, Sections: []assistant.PickedSection{{Kind: "element", Title: "1. button"}}},
			Via:    `Laptop <img src=//evil.test/x>`,
		},
	})
	if !strings.Contains(out, "From the extension") || !strings.Contains(out, `data-picked-via>via Laptop &lt;img src=//evil.test/x&gt;</span>`) || !strings.Contains(out, "ti-puzzle") {
		t.Fatalf("the extension's card reads %s", out)
	}
}

// New assistant is a text button above the rows and the first control after
// the head; Memory and Templates stay icons in the head.
func TestTheListStartsWithNewAssistantInWords(t *testing.T) {
	for _, coders := range [][]AssistantCoderOption{
		{{ID: "claude", Label: "Claude"}},
		{{ID: "claude", Label: "Claude"}, {ID: "codex", Label: "Codex"}},
	} {
		data := assistantCtxData(AssistantCard{ID: "c1", Title: "One", URL: "/assistants/c1"})
		data.Coders = coders
		out := renderAssistantCtx(t, data)
		head := out[:strings.Index(out, "data-assistant-new-primary")]
		if strings.Contains(head, "data-assistant-new-label") {
			t.Fatal("the head still holds the new assistant control")
		}
		row := out[strings.Index(out, "data-assistant-new-primary"):]
		if !strings.Contains(row[:strings.Index(row, "</button>")], `btn btn-primary w-100`) || !strings.Contains(row, `New assistant`) || !strings.Contains(row, `(Ctrl&#43;T)"`) {
			t.Fatalf("the primary row does not name New assistant with its key: %s", row[:400])
		}
		if strings.Index(out, "data-assistant-new-primary") > strings.Index(out, "data-ctx-filter") {
			t.Fatal("New assistant does not come before the filter")
		}
		if !strings.Contains(head, `aria-label="Memory"`) {
			t.Fatal("Memory left the head")
		}
	}
	guest := assistantCtxData(AssistantCard{ID: "c1", Title: "One", URL: "/assistants/c1"})
	guest.Access = Access{Guest: true}
	if strings.Contains(renderAssistantCtx(t, guest), "data-assistant-new-primary") {
		t.Fatal("a guest gets New assistant")
	}
}
