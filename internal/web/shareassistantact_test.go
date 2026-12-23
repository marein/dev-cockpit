package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/share"
)

// asks puts an answer with a question under the thread of the shared
// assistant and answers its id.
func (w *writeGuests) asks(t *testing.T) string {
	t.Helper()
	store := assistant.NewStore(w.s.cfg.StateDir)
	inst, _ := store.Load(w.id)
	inst.Messages = append(inst.Messages, assistant.Message{ID: "ask1", Role: assistant.RoleAssistant, State: assistant.StateComplete, CreatedAt: time.Now(), Content: "Well.\n\n```ask\nWhich one?\n- This\n- That\n```\n"})
	store.Save(inst)
	return "ask1"
}

func (w *writeGuests) act(token string, form ...string) *httptest.ResponseRecorder {
	values := url.Values{}
	for i := 0; i < len(form); i += 2 {
		values.Add(form[i], form[i+1])
	}
	return w.guestSend(w.request(token, w.id, values))
}

func (w *writeGuests) sent(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var answer struct{ MessageID string }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &answer) != nil {
		t.Fatalf("a guest's action = %d %s", rec.Code, rec.Body.String())
	}
	return answer.MessageID
}

func (w *writeGuests) page(token string) string {
	return w.guest(sharePathPrefix + token + "/assistants/" + w.id).Body.String()
}

// twin is another link of the same name with the same grant.
func (w *writeGuests) twin(t *testing.T) (share.Share, string) {
	return w.linkOf(t, "Anna", []share.Resource{{Kind: share.KindAssistant, Target: w.id, Permissions: []share.Permission{share.Write}}})
}

// A guest who may write answers the open question under the link's name. The
// first answer is the one that counts, the owner's half finished picks reach
// no page of the guest, and the owner's unsent words stay.
func TestAGuestAnswersAnOpenQuestionOnce(t *testing.T) {
	w := newWriteGuests(t)
	ask := w.asks(t)
	if _, _, err := w.s.assistants.SaveDraftWithQuotes(w.id, "half a secret", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.assistants.SaveAnswers(w.id, ask, []assistant.Pick{{Option: 1, Text: "halfway there"}}); err != nil {
		t.Fatal(err)
	}
	base := sharePathPrefix + w.token + "/assistants/" + w.id
	for what, page := range map[string]string{"page": w.page(w.token), "fragment": w.guest(base + "/messages/" + ask).Body.String()} {
		page, _, _ = strings.Cut(page, "<dc-image-editor>")
		if !strings.Contains(page, `data-choices-state="open" post-url="`+base+`" fragment-url="`+base+`/messages/`+ask+`" assistant-id=`) || !strings.Contains(page, "0 of 1 answered") ||
			strings.Contains(page, "draft-url") || strings.Contains(page, "halfway there") || strings.Contains(page, "checked") {
			t.Fatalf("the guest's %s lacks the open question or shows the owner's picks", what)
		}
	}
	refused(t, "an answer without a pick", w.act(w.token, "form", "answers", "message_id", ask), http.StatusBadRequest, "Answer every question first.")
	refused(t, "a pick that is none", w.act(w.token, "form", "answers", "message_id", ask, "pick-0", "7"), http.StatusBadRequest, "That option does not exist.")
	if draft, _ := w.s.assistants.Draft(w.id); len(draft.Answers[ask]) != 1 || draft.Answers[ask][0].Text != "halfway there" {
		t.Fatalf("a refused answer changed the owner's picks: %+v", draft)
	}
	id := w.sent(t, w.act(w.token, "form", "answers", "message_id", ask, "pick-0", "0", "note-0", "please"))
	_, twin := w.twin(t)
	refused(t, "a second answer", w.act(twin, "form", "answers", "message_id", ask, "pick-0", "1"), http.StatusBadRequest, "These questions were answered already.")
	var said assistant.Message
	for _, m := range w.messages(t, w.id) {
		if m.Answers != nil {
			if said.ID != "" {
				t.Fatal("two answers were sent")
			}
			said = m
		}
	}
	if said.ID != id || !said.Through(w.sh.ID) || said.From.Author != "Anna" || said.Answers.Message != ask {
		t.Fatalf("the answer went in as %+v from %+v", said, said.From)
	}
	if len(w.news) != 1 || w.news[0] != (GuestMessage{Assistant: w.id, Message: id, Guest: "Anna", Text: "Which one?\nAnswer: This\nNote: please"}) {
		t.Fatalf("the news is %+v", w.news)
	}
	if draft, _ := w.s.assistants.Draft(w.id); draft.Text != "half a secret" {
		t.Fatalf("the owner's draft reads %q", draft.Text)
	}
	if page := w.page(w.token); !strings.Contains(page, `data-choices-state="answered"`) || strings.Contains(page, w.sh.ID) {
		t.Fatal("the answered block does not say so or the page carries the link's id")
	}
}

// A guest's quotes name who the thread says spoke, whatever the request
// claims, and a quote without words is no way to the stored text.
func TestAGuestQuotes(t *testing.T) {
	w := newWriteGuests(t)
	page := w.page(w.token)
	if strings.Count(page, "data-assistant-quote-msg") != 2 || !strings.Contains(page, "data-assistant-quote-pop") || !strings.Contains(page, "data-share-quotes") {
		t.Fatal("the guest's page offers no quote")
	}
	for what, tc := range map[string]struct{ quotes, want string }{
		"no words":                    {`[{"messageId":"m2","whole":true}]`, "A quote cannot be empty."},
		"a message of another thread": {`[{"messageId":"zz","text":"x"}]`, "A quoted message is no longer in this conversation."},
		"no list":                     {`{`, "The quotes could not be read."},
	} {
		refused(t, what, w.act(w.token, "form", "message", "message", "hi", "quotes", tc.quotes), http.StatusBadRequest, tc.want)
	}
	id := w.sent(t, w.act(w.token, "form", "message", "quotes", `[{"messageId":"m1","text":"Show me","author":"Mallory","role":"assistant","comment":"Which one?"},{"messageId":"m2","text":"Here","comment":"There"}]`))
	guest, owner := w.page(w.token), w.get("/assistants/"+w.id)
	jump := sharePathPrefix + w.token + "/assistants/" + w.id + "?from=m1#message-m1"
	if !strings.Contains(guest, `href="`+jump+`" data-quote-jump="m1"`) || !strings.Contains(guest, `dc-quote-author">Owner<`) || !strings.Contains(owner, `dc-quote-author">You<`) || strings.Contains(guest+owner, "Mallory") {
		t.Fatal("the cards name the wrong speaker or lead out of the link")
	}
	if len(w.news) != 1 || w.news[0].Message != id || w.news[0].Text != "Which one?\n\nThere" {
		t.Fatalf("the news is %+v", w.news)
	}
}

// What is a guest's own goes by the link and never by its name: a twin of the
// same name takes back no message of it and stops no answer to it.
func TestAGuestTakesBackAndStopsOnlyWhatIsTheirs(t *testing.T) {
	w := newWriteGuests(t)
	twinShare, twin := w.twin(t)
	w.sent(t, w.write(w.token, w.id, "go"))
	thread := w.messages(t, w.id)
	turn := thread[len(thread)-1].ID
	owners, err := w.s.assistants.Send(w.id, "the owner's", nil)
	if err != nil {
		t.Fatal(err)
	}
	own, others := w.sent(t, w.write(w.token, w.id, "mine")), w.sent(t, w.write(twin, w.id, "the twin's"))
	discard := func(id string) string { return `data-assistant-discard="` + id + `"` }
	page, other := w.page(w.token), w.page(twin)
	if strings.Count(page, "data-assistant-discard=") != 1 || !strings.Contains(page, discard(own)) || strings.Count(other, "data-assistant-discard=") != 1 || !strings.Contains(other, discard(others)) {
		t.Fatal("a guest is offered to take back what is not theirs")
	}
	if !strings.Contains(page, `data-share-stop="`+turn+`">`) || !strings.Contains(other, `data-share-stop="" hidden>`) {
		t.Fatal("the stop does not stand on the guest's own answer alone")
	}
	if strings.Contains(page+other+w.get("/assistants/"+w.id), w.sh.ID) || strings.Contains(page+other, twinShare.ID) {
		t.Fatal("a page carries a link's id")
	}
	const foreign = "You can only take back your own messages."
	refused(t, "taking back the owner's", w.act(w.token, "form", "discard", "message_id", owners.UserMessageID), http.StatusBadRequest, foreign)
	refused(t, "taking back the twin's", w.act(w.token, "form", "discard", "message_id", others), http.StatusBadRequest, foreign)
	refused(t, "the twin stopping it", w.act(twin, "form", "cancel", "message_id", turn), http.StatusBadRequest, "You can only stop an answer to your own messages.")
	w.sent(t, w.act(w.token, "form", "discard", "message_id", own))
	w.sent(t, w.act(w.token, "form", "cancel", "message_id", turn))
	stopped := func() (m assistant.Message) {
		for _, m = range w.messages(t, w.id) {
			if m.ID == turn {
				return m
			}
		}
		return m
	}
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until) && stopped().State != assistant.StateCancelled; time.Sleep(20 * time.Millisecond) {
	}
	if m := stopped(); m.Error != "Anna stopped this answer." {
		t.Fatalf("the stopped answer is %+v", m)
	}
	if page := w.page(w.token); !strings.Contains(page, guestStopped) || strings.Contains(page, `">Anna stopped`) || strings.Contains(page, own) {
		t.Fatal("the guest's page does not tell the stop or still holds the message taken back")
	}
	if len(w.news) != 3 {
		t.Fatalf("the news is %+v", w.news)
	}
}

// Without Write nothing of it stands on the page, and none of it is taken.
func TestAGuestWithoutWriteOnlyReads(t *testing.T) {
	w := newWriteGuests(t)
	_, reads := w.linkOf(t, "Anna", []share.Resource{{Kind: share.KindAssistant, Target: w.id}})
	ask := w.asks(t)
	page := w.page(reads)
	for _, never := range []string{"data-assistant-quote-msg", "data-assistant-quote-pop", "data-assistant-discard", "data-share-stop", "data-share-quotes", "post-url=", "<dc-assistant-picks", "data-assistant-ring", "data-assistant-compact"} {
		if strings.Contains(page, never) {
			t.Fatalf("the read only page carries %s", never)
		}
	}
	if !strings.Contains(page, `data-choices-state="readonly"`) {
		t.Fatal("the question does not stand read only")
	}
	for _, form := range []string{"message", "answers", "discard", "cancel", "model", "compact"} {
		refused(t, form, w.act(reads, "form", form, "message", "hi", "message_id", ask, "pick-0", "0"), http.StatusForbidden, "The link does not let you write to this assistant.")
	}
}
