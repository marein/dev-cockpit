package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/chatbot"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/share"
)

// writeGuests is a shared assistant with a link of Anna's that grants Write
// on it and stands on the other one read only, and the news her messages
// ring.
type writeGuests struct {
	*sharedAssistant
	sh    share.Share
	token string
	news  []GuestMessage
}

func newWriteGuests(t *testing.T) *writeGuests {
	t.Helper()
	path := os.Getenv("PATH")
	w := &writeGuests{sharedAssistant: newSharedAssistant(t)}
	t.Setenv("PATH", path)
	w.s.cfg.MaxRequestBodySize = config.DefaultMaxRequestBody
	w.s.SetGuestMessage(func(m GuestMessage) { w.news = append(w.news, m) })
	w.sh, w.token = w.linkOf(t, "Anna", []share.Resource{
		{Kind: share.KindAssistant, Target: w.id, Permissions: []share.Permission{share.Write}},
		{Kind: share.KindAssistant, Target: w.other},
	})
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(w.turns, "gate"), nil, 0o644)
		for until := time.Now().Add(10 * time.Second); time.Now().Before(until) && !w.idle(); time.Sleep(20 * time.Millisecond) {
		}
	})
	return w
}

// idle reports that no turn runs and none is about to start from the queue.
func (w *writeGuests) idle() bool {
	inst, err := w.s.assistants.Get(w.id)
	if err != nil {
		return true
	}
	for _, m := range inst.Messages {
		if m.State == assistant.StateQueued || m.State == assistant.StateStreaming {
			return false
		}
	}
	return w.s.assistants.RunningSince(w.id).IsZero()
}

func (w *writeGuests) linkOf(t *testing.T, name string, resources []share.Resource) (share.Share, string) {
	t.Helper()
	sh, token, err := w.s.shares.Create(name, resources, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return sh, token
}

func (w *writeGuests) request(token, id string, form url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, sharePathPrefix+token+"/assistants/"+id, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-Token", guestCSRF(token))
	return req
}

func (w *writeGuests) write(token, id, text string) *httptest.ResponseRecorder {
	return w.guestSend(w.request(token, id, url.Values{"form": {"message"}, "message": {text}}))
}

func refused(t *testing.T, what string, rec *httptest.ResponseRecorder, code int, words string) {
	t.Helper()
	var answer struct{ Error string }
	if rec.Code != code || json.Unmarshal(rec.Body.Bytes(), &answer) != nil || answer.Error != words {
		t.Fatalf("%s = %d %s, want %d %q", what, rec.Code, rec.Body.String(), code, words)
	}
}

func (w *writeGuests) messages(t *testing.T, id string) []assistant.Message {
	t.Helper()
	inst, err := w.s.assistants.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return inst.Messages
}

// A guest whose link grants Write sends a message as one of the user's under
// the link's name, whatever the form says of an author, the next one waits
// while the turn runs, each is news once, and the owner's unsent words stay.
func TestAGuestWritesToTheAssistantItsLinkGrantsWriteOn(t *testing.T) {
	w := newWriteGuests(t)
	if _, _, err := w.s.assistants.SaveDraftWithQuotes(w.id, "half a secret", nil, nil); err != nil {
		t.Fatal(err)
	}
	page := w.guest(sharePathPrefix + w.token + "/assistants/" + w.id).Body.String()
	if !strings.Contains(page, "data-share-composer") || !strings.Contains(page, `placeholder="Message as Anna"`) || strings.Contains(page, "Read only") || strings.Contains(page, "half a secret") {
		t.Fatal("the page with Write lacks its box, says read only or shows the owner's draft")
	}
	before := len(w.messages(t, w.id))
	form := url.Values{"form": {"message"}, "message": {" Ship it\n"}, "author": {"Markus"}, "source": {"slack"}, "from": {"x"}, "link": {"x"}}
	rec := w.guestSend(w.request(w.token, w.id, form))
	var sent map[string]string
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &sent) != nil || len(sent) != 1 || sent["messageId"] == "" {
		t.Fatalf("the send = %d %s", rec.Code, rec.Body.String())
	}
	if rec := w.write(w.token, w.id, "And test it"); rec.Code != http.StatusOK {
		t.Fatalf("the second send = %d %s", rec.Code, rec.Body.String())
	}
	got := w.messages(t, w.id)[before:]
	if len(got) != 3 || got[0].Content != "Ship it" || got[0].State != assistant.StateComplete || got[1].Role != assistant.RoleAssistant || got[2].Content != "And test it" || got[2].State != assistant.StateQueued {
		t.Fatalf("the thread took %+v", got)
	}
	for _, m := range []assistant.Message{got[0], got[2]} {
		if m.Role != assistant.RoleUser || m.From == nil || *m.From != (assistant.From{Source: assistant.FromLink, Author: "Anna", Link: w.sh.ID}) || len(m.Attachments) != 0 || len(m.Quotes) != 0 {
			t.Fatalf("a guest's message is stored as %+v from %+v", m, m.From)
		}
	}
	if draft, _ := w.s.assistants.Draft(w.id); draft.Text != "half a secret" {
		t.Fatalf("the owner's draft reads %q", draft.Text)
	}
	if len(w.news) != 2 || w.news[0] != (GuestMessage{Assistant: w.id, Message: got[0].ID, Guest: "Anna", Text: "Ship it"}) || w.news[1].Message != got[2].ID {
		t.Fatalf("the news is %+v", w.news)
	}
	guest, owner := w.guest(sharePathPrefix+w.token+"/assistants/"+w.id).Body.String(), w.get("/assistants/"+w.id)
	for who, page := range map[string]string{"guest": guest, "owner": owner} {
		if strings.Count(page, `title="From a shared link, by Anna"`) != 2 || !strings.Contains(page, ">Waiting</span>") {
			t.Fatalf("the %s's page does not name Anna twice with one message waiting", who)
		}
		if strings.Contains(page, w.sh.ID) {
			t.Fatalf("the %s's page carries the link's id", who)
		}
	}
	if !strings.Contains(guest, `text-truncate">Owner</span>`) || strings.Contains(guest, ">You<") || !strings.Contains(owner, `text-truncate">You</span>`) {
		t.Fatal("the owner's message does not read Owner to the guest and You to the owner")
	}
	thread, _ := w.s.ChatAssistants(assistant.FromSlack).Read(w.id)
	if head := chatbot.Written(thread.Messages[before]); head != "Written by Anna through a shared link" {
		t.Fatalf("a chat thread names it %q", head)
	}
}

// Nothing of a guest's writes to an assistant whose link does not grant it:
// another assistant of the link, a link stored without a grant, a wrong CSRF
// token, the local socket, any action of the owner's form.
func TestAGuestWritesNowhereElse(t *testing.T) {
	w := newWriteGuests(t)
	_, reads := w.linkOf(t, "Bert", []share.Resource{{Kind: share.KindAssistant, Target: w.id}})
	const denied = "The link does not let you write to this assistant."
	refused(t, "another assistant of the link", w.write(w.token, w.other, "hi"), http.StatusForbidden, denied)
	refused(t, "a link without the grant", w.write(reads, w.id, "hi"), http.StatusForbidden, denied)
	for _, target := range []string{sharePathPrefix + w.token + "/assistants/" + w.other, sharePathPrefix + reads + "/assistants/" + w.id} {
		if page := w.guest(target).Body.String(); strings.Contains(page, "data-share-composer") || !strings.Contains(page, "Read only") {
			t.Fatalf("%s offers a box or does not say read only", target)
		}
	}
	forged := w.request(w.token, w.id, url.Values{"form": {"message"}, "message": {"hi"}})
	forged.Header.Set("X-CSRF-Token", guestCSRF(reads))
	if rec := w.guestSend(forged); rec.Code != http.StatusForbidden {
		t.Fatalf("another link's CSRF token = %d", rec.Code)
	}
	local := w.request(w.token, w.id, url.Values{"form": {"message"}, "message": {"hi"}})
	if rec := w.guestSend(local.WithContext(context.WithValue(local.Context(), localCallKey, true))); rec.Code != http.StatusForbidden {
		t.Fatalf("the local socket = %d", rec.Code)
	}
	for _, action := range []string{"", "delete", "rename", "retry", "pin", "draft", "answers-draft", "new", "slack-tie", "slack-untie", "telegram-tie", "telegram-untie"} {
		rec := w.guestSend(w.request(w.token, w.id, url.Values{"form": {action}, "message": {"m1"}, "title": {"mine"}, "message_id": {"m1"}, "pinned": {"true"}}))
		refused(t, "the owner's "+action, rec, http.StatusBadRequest, "That action isn't available on this page.")
	}
	for _, path := range []string{"/assistants/new", "/assistants/" + w.id + "/stt", "/assistants/" + w.id + "/draft"} {
		req := httptest.NewRequest(http.MethodPost, sharePathPrefix+w.token+path, nil)
		req.Header.Set("X-CSRF-Token", guestCSRF(w.token))
		if rec := w.guestSend(req); rec.Code != http.StatusNotFound {
			t.Fatalf("POST %s = %d", path, rec.Code)
		}
	}
	if len(w.messages(t, w.id)) != 2 || len(w.messages(t, w.other)) != 0 || len(w.news) != 0 {
		t.Fatalf("something was written: %+v, news %+v", w.messages(t, w.id), w.news)
	}
}

// The grant is read from the link on every send: taken away it refuses the
// next one, and an assistant off the link and an ended link answer the 404 of
// any address that does not exist.
func TestAGuestsWriteEndsWithItsGrant(t *testing.T) {
	w := newWriteGuests(t)
	entry := share.Resource{Kind: share.KindAssistant, Target: w.id}
	if err := w.s.shares.Apply(w.sh.ID, share.Change{Grants: []share.Resource{entry}}); err != nil {
		t.Fatal(err)
	}
	refused(t, "a send after Write went", w.write(w.token, w.id, "hi"), http.StatusForbidden, "The link does not let you write to this assistant.")
	if err := w.s.shares.Apply(w.sh.ID, share.Change{Remove: []share.Resource{entry}}); err != nil {
		t.Fatal(err)
	}
	const gone = "The page you're looking for doesn't exist or has moved."
	refused(t, "a send off the link", w.write(w.token, w.id, "hi"), http.StatusNotFound, gone)
	if err := w.s.shares.Revoke(w.sh.ID); err != nil {
		t.Fatal(err)
	}
	refused(t, "a send on a revoked link", w.write(w.token, w.id, "hi"), http.StatusNotFound, gone)
	if len(w.messages(t, w.id)) != 2 {
		t.Fatal("a refused send was stored")
	}
}

// A message the assistant does not take is refused with why. Without scripts
// the page comes back with the words in the box, one that went through leads
// back to it.
func TestARefusedMessageKeepsItsWords(t *testing.T) {
	w := newWriteGuests(t)
	refused(t, "an empty message", w.write(w.token, w.id, " \n"), http.StatusBadRequest, "Type a message first.")
	long := "<b>" + strings.Repeat("x", assistant.MaxPromptBytes)
	plain := func(text string) *httptest.ResponseRecorder {
		req := w.request(w.token, w.id, url.Values{"form": {"message"}, "message": {text}})
		req.Header.Set("Accept", "text/html")
		return w.guestSend(req)
	}
	rec := plain(long)
	if body := rec.Body.String(); rec.Code != http.StatusBadRequest || !strings.Contains(body, "&lt;b&gt;xxx") || !strings.Contains(body, "That message is too long. Keep it under") {
		t.Fatalf("a long message = %d", rec.Code)
	}
	if rec := plain("hi"); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != sharePathPrefix+w.token+"/assistants/"+w.id {
		t.Fatalf("a send without scripts = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

// lateBody is a request's body a guest holds back, meanwhile runs once the
// server waits for it.
type lateBody struct {
	io.Reader
	meanwhile func()
}

func (b *lateBody) Read(p []byte) (int, error) {
	if b.meanwhile != nil {
		b.meanwhile()
		b.meanwhile = nil
	}
	return b.Reader.Read(p)
}

// A message whose words arrive after its grant or its link went is refused
// like one sent then, however early its request began.
func TestAMessageHeldBackPastItsGrantStartsNothing(t *testing.T) {
	const gone = "The page you're looking for doesn't exist or has moved."
	w := newWriteGuests(t)
	entry := share.Resource{Kind: share.KindAssistant, Target: w.id}
	for what, tc := range map[string]struct {
		meanwhile func(id string) error
		code      int
		words     string
	}{
		"Write taken away":      {func(id string) error { return w.s.shares.Apply(id, share.Change{Grants: []share.Resource{entry}}) }, http.StatusForbidden, "The link does not let you write to this assistant."},
		"the assistant removed": {func(id string) error { return w.s.shares.Apply(id, share.Change{Remove: []share.Resource{entry}}) }, http.StatusNotFound, gone},
		"the link revoked":      {w.s.shares.Revoke, http.StatusNotFound, gone},
	} {
		sh, token := w.linkOf(t, "Anna", []share.Resource{
			{Kind: share.KindAssistant, Target: w.id, Permissions: []share.Permission{share.Write}},
			{Kind: share.KindAssistant, Target: w.other},
		})
		req := w.request(token, w.id, url.Values{"form": {"message"}, "message": {"hi"}})
		req.Body = io.NopCloser(&lateBody{Reader: req.Body, meanwhile: func() {
			if err := tc.meanwhile(sh.ID); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
		}})
		refused(t, what, w.guestSend(req), tc.code, tc.words)
	}
	if len(w.messages(t, w.id)) != 2 || len(w.news) != 0 {
		t.Fatalf("a held message was taken: %+v, news %+v", w.messages(t, w.id), w.news)
	}
}

// A body over the server's limit and one that breaks off are refused as such.
func TestABodyThatDoesNotArriveIsRefused(t *testing.T) {
	w := newWriteGuests(t)
	large := w.request(w.token, w.id, url.Values{"form": {"message"}, "message": {"hello"}})
	large.Body = http.MaxBytesReader(nil, large.Body, 8)
	refused(t, "a large body", w.guestSend(large), http.StatusRequestEntityTooLarge, "The request exceeds the maximum allowed size.")
	broken := w.request(w.token, w.id, nil)
	broken.Body = io.NopCloser(io.MultiReader(strings.NewReader("form=message&message=half"), &brokenBody{}))
	refused(t, "a broken body", w.guestSend(broken), http.StatusBadRequest, "The request arrived incomplete.")
	if len(w.messages(t, w.id)) != 2 {
		t.Fatal("half a message was taken")
	}
}

type brokenBody struct{}

func (*brokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
