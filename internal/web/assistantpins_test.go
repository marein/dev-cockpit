package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

func bubbleOf(t *testing.T, page, id string) string {
	t.Helper()
	at := strings.Index(page, `<div id="message-`+id+`"`)
	if at < 0 {
		t.Fatalf("no bubble of %s", id)
	}
	rest := page[at:]
	if next := strings.Index(rest[1:], `<div id="message-`); next >= 0 {
		rest = rest[:next+1]
	}
	return rest
}

var (
	shownMark  = regexp.MustCompile(`<i class="ti ti-pinned" data-pin-on>|title="Pinned" data-pin-on>`)
	pinControl = regexp.MustCompile(`data-assistant-pin[\s>]|data-assistant-unpin`)
	pinEntries = regexp.MustCompile(`data-assistant-pin-entry="([^"]+)"`)
	pinRows    = regexp.MustCompile(`data-pin-bar-row="([^"]+)"`)
)

// idsOf are the messages a pattern names in a page, in its order.
func idsOf(re *regexp.Regexp, page string) string {
	var ids []string
	for _, m := range re.FindAllStringSubmatch(page, -1) {
		ids = append(ids, m[1])
	}
	return strings.Join(ids, " ")
}

// The owner pins a message from its bubble, every render of the thread shows
// the mark from then on, and taking it away answers the pins without it.
func TestTheOwnerPinsAMessageOfTheThread(t *testing.T) {
	sa := newSharedAssistant(t)
	rec := sa.post("/assistants/"+sa.id, url.Values{"form": {"pin"}, "message": {"m2"}, "pinned": {"true"}})
	var answer struct{ Pins assistant.Pins }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &answer) != nil || !answer.Pins.Pinned("m2") || answer.Pins.Rev != 1 || answer.Pins.Assistant != sa.id {
		t.Fatalf("the pin answered %d %s", rec.Code, rec.Body.String())
	}
	page := sa.get("/assistants/" + sa.id)
	pinned, plain := bubbleOf(t, page, "m2"), bubbleOf(t, page, "m1")
	if !strings.Contains(pinned, `data-pin-rev="1" data-pinned`) || !strings.Contains(pinned, `btn-orange px-2`) || !strings.Contains(pinned, `aria-pressed="true"`) || !shownMark.MatchString(pinned) {
		t.Fatalf("the pinned bubble reads %s", pinned)
	}
	if strings.Contains(plain, "data-pinned") || strings.Contains(plain, "btn-orange") || !strings.Contains(plain, `aria-pressed="false"`) || shownMark.MatchString(plain) {
		t.Fatalf("the bubble that is not pinned reads %s", plain)
	}
	if one := sa.get("/assistants/" + sa.id + "/messages/m2"); !strings.Contains(one, "data-pinned") {
		t.Fatalf("the message fragment lacks the mark: %s", one)
	}
	if batch := sa.get("/assistants/" + sa.id + "/messages?after=m1"); !strings.Contains(bubbleOf(t, batch, "m2"), "data-pinned") {
		t.Fatalf("the batch lacks the mark: %s", batch)
	}
	for name, form := range map[string]url.Values{
		"no state":          {"form": {"pin"}, "message": {"m2"}},
		"a missing message": {"form": {"pin"}, "message": {"nothere"}, "pinned": {"true"}},
	} {
		if rec := sa.post("/assistants/"+sa.id, form); rec.Code != http.StatusSeeOther {
			t.Fatalf("%s answered %d", name, rec.Code)
		}
	}
	rec = sa.post("/assistants/"+sa.id, url.Values{"form": {"pin"}, "message": {"m2"}, "pinned": {"false"}})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"m2"`) {
		t.Fatalf("the unpin answered %d %s", rec.Code, rec.Body.String())
	}
}

// A guest sees the marks of the shared assistant and no control, its post is
// no address of the link, and its stream carries the pins.
func TestAGuestSeesThePinsAndCannotSetThem(t *testing.T) {
	sa := newSharedAssistant(t)
	if rec := sa.post("/assistants/"+sa.id, url.Values{"form": {"pin"}, "message": {"m2"}, "pinned": {"true"}}); rec.Code != http.StatusOK {
		t.Fatalf("the pin answered %d", rec.Code)
	}
	base := sa.link(t, []string{"shop"}, sa.id)
	page := sa.guest(base + "/assistants/" + sa.id).Body.String()
	if !shownMark.MatchString(bubbleOf(t, page, "m2")) || shownMark.MatchString(bubbleOf(t, page, "m1")) || pinControl.MatchString(page) {
		t.Fatalf("the guest's thread reads %s", page)
	}
	if batch := sa.guest(base + "/assistants/" + sa.id + "/messages?after=m1").Body.String(); !strings.Contains(bubbleOf(t, batch, "m2"), "data-pinned") || pinControl.MatchString(batch) {
		t.Fatalf("the guest's batch reads %s", batch)
	}
	form := url.Values{"form": {"pin"}, "message": {"m2"}, "pinned": {"false"}}
	req := httptest.NewRequest(http.MethodPost, base+"/assistants/"+sa.id, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := sa.guestSend(req); rec.Code != http.StatusNotFound {
		t.Fatalf("the guest's unpin answered %d", rec.Code)
	}
	inst, _ := sa.s.assistants.Get(sa.id)
	if !sa.s.assistants.Pins(inst).Pinned("m2") {
		t.Fatal("the guest's post took the pin away")
	}
	pins := sa.s.assistants.Pins(inst)
	frame, ok := guestFrame(inst, assistant.StreamEvent{Kind: assistant.FramePins, Pins: &pins, MessageID: "x"})
	if !ok || frame.Pins == nil || !frame.Pins.Pinned("m2") || frame.MessageID != "" {
		t.Fatalf("the guest's pins frame reads %+v", frame)
	}
}

// The pin bar stands over the thread while the assistant has pins, a row per
// pin, the newest first, with its place, who wrote it and its first words as
// plain text, and its list beside it, rendered for the dropdown and the sheet
// with the address that lands on each and Unpin. Its address answers the
// rows and the list alone, a message that left the thread leaves it, an
// unpinned one is gone and without pins the bar takes no room.
func TestThePinBarShowsThePinnedMessagesNewestFirst(t *testing.T) {
	sa := newSharedAssistant(t)
	if page := sa.get("/assistants/" + sa.id); !regexp.MustCompile(`<dc-pin-bar [^>]* hidden>`).MatchString(page) || idsOf(pinRows, page) != "" {
		t.Fatalf("the bar without pins reads %s", page)
	}
	for _, id := range []string{"m1", "m2"} {
		if rec := sa.post("/assistants/"+sa.id, url.Values{"form": {"pin"}, "message": {id}, "pinned": {"true"}}); rec.Code != http.StatusOK {
			t.Fatalf("pinning %s answered %d", id, rec.Code)
		}
	}
	bar := sa.get("/assistants/" + sa.id + "/pins")
	if idsOf(pinRows, bar) != "m2 m1" || idsOf(pinEntries, bar) != "m2 m1" || !strings.Contains(bar, `data-pins-rev="2"`) {
		t.Fatalf("the bar's address answers %s", bar)
	}
	first := bar[strings.Index(bar, `data-pin-bar-row="m2"`):strings.Index(bar, `data-pin-bar-row="m1"`)]
	if !strings.Contains(first, "Pin 1 of 2") || !strings.Contains(first, ">Claude<") || !strings.Contains(first, "Here: the proof, see ") || strings.Contains(first, "](") {
		t.Fatalf("the bar's first row reads %s", first)
	}
	if second := bar[strings.Index(bar, `data-pin-bar-row="m1"`):strings.Index(bar, "data-pins-list")]; !strings.Contains(second, "Pin 2 of 2") || !strings.Contains(second, ">You<") || !strings.Contains(second, "Show me") || !strings.Contains(second, " hidden>") {
		t.Fatalf("the bar's second row reads %s", second)
	}
	entry := bar[strings.Index(bar, `data-assistant-pin-entry="m2"`):strings.Index(bar, `data-assistant-pin-entry="m1"`)]
	if !strings.Contains(entry, `href="/assistants/`+sa.id+`?from=m2#message-m2"`) || !strings.Contains(entry, `name="message" value="m2"`) || !strings.Contains(entry, `name="pinned" value="false"`) {
		t.Fatalf("the list's entry reads %s", entry)
	}
	page := sa.get("/assistants/" + sa.id)
	if !strings.Contains(page, `list-url="/assistants/`+sa.id+`/pins"`) || regexp.MustCompile(`<dc-pin-bar [^>]* hidden>`).MatchString(page) || idsOf(pinRows, page) != "m2 m1" || idsOf(pinEntries, page) != "m2 m1" {
		t.Fatalf("the page's bar reads %s", page)
	}
	inst, _ := sa.s.assistants.Get(sa.id)
	inst.Messages = inst.Messages[1:]
	if left := sa.s.pinsData(inst, ""); len(left.Pins) != 1 || left.Pins[0].ID != "m2" || left.Pins[0].Number != 1 {
		t.Fatalf("a message that left the thread stays in the bar: %+v", left.Pins)
	}
	if guest := sa.s.pinsData(inst, "/share/t"); len(guest.Pins) != 1 || guest.Pins[0].URL != "/share/t/assistants/"+sa.id+"?from=m2#message-m2" {
		t.Fatalf("a guest's pin lands under the link: %+v", guest.Pins)
	}
	if rec := sa.post("/assistants/"+sa.id, url.Values{"form": {"pin"}, "message": {"m2"}, "pinned": {"false"}}); rec.Code != http.StatusOK {
		t.Fatalf("the unpin answered %d", rec.Code)
	}
	if got := idsOf(pinRows, sa.get("/assistants/"+sa.id+"/pins")); got != "m1" {
		t.Fatalf("after the unpin the bar holds %q", got)
	}
}

// A guest reads the pin bar of the shared assistant and its list without
// Unpin, every entry landing inside the link, and another assistant's is no
// address.
func TestAGuestReadsThePinBar(t *testing.T) {
	sa := newSharedAssistant(t)
	if rec := sa.post("/assistants/"+sa.id, url.Values{"form": {"pin"}, "message": {"m2"}, "pinned": {"true"}}); rec.Code != http.StatusOK {
		t.Fatalf("the pin answered %d", rec.Code)
	}
	base := sa.link(t, []string{"shop"}, sa.id)
	for _, target := range []string{base + "/assistants/" + sa.id + "/pins", base + "/assistants/" + sa.id} {
		rec := sa.guest(target)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || idsOf(pinRows, body) != "m2" || !strings.Contains(body, `href="`+base+`/assistants/`+sa.id+`?from=m2#message-m2"`) || pinControl.MatchString(body) || strings.Contains(body, `name="pinned"`) {
			t.Fatalf("%s answered %d %s", target, rec.Code, body)
		}
	}
	sa.notFound(t, "another assistant's pins", base+"/assistants/"+sa.other+"/pins")
}
