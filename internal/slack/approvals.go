package slack

import (
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
)

const (
	approvalApprove = "approval-approve"
	approvalDecline = "approval-decline"
)

// closedWords is what a posted approval shows once its question closed, by
// the answer it closed with. The note of how the action went follows in the
// thread.
var closedWords = map[string]string{
	"approved":  "Approved.",
	"declined":  "Declined.",
	"expired":   "Expired.",
	"withdrawn": "Withdrawn.",
}

// approvalBlocks is an approval the way the thread shows it while it waits:
// the line it is read by and its rows, whole, with Approve and Decline.
// Nothing of a row is cut on the way. One too long for a message of Slack,
// or with a row the cockpit cut, offers Decline alone and leaves Approve to
// the cockpit, so Approve never settles what the thread did not show.
func approvalBlocks(a Approval) (string, []block) {
	texts := []string{"*" + markdown.MrkdwnEscape(a.What) + "*"}
	var notes []string
	for _, row := range a.Rows {
		value := markdown.MrkdwnEscape(row.Value)
		label := markdown.MrkdwnEscape(flat(row.Label))
		switch {
		case row.Note:
			notes = append(notes, flat(value))
		case row.Code:
			if label != "" {
				texts = append(texts, "*"+label+"*")
			}
			texts = append(texts, fence+"\n"+value+"\n"+fence)
		default:
			texts = append(texts, "*"+label+":* "+value)
		}
	}
	note := strings.Join(notes, " ")
	blocks, fits := sections(texts, maxBlocks-3)
	whole := fits && utf8.RuneCountInString(note) <= sectionLimit && !slices.ContainsFunc(a.Rows, func(row Row) bool { return row.Cut })
	if note != "" {
		blocks = append(blocks, contextLine(cut(note, sectionLimit)))
	}
	var buttons []block
	if whole {
		buttons = append(buttons, button("Approve", approvalApprove, a.ID, "primary"))
	} else {
		blocks = append(blocks, contextLine("Too long to show in full. Approve it in the cockpit."))
	}
	blocks = append(blocks, actions("approval", append(buttons, button("Decline", approvalDecline, a.ID, "danger"))...))
	return cut("Approval needed: "+markdown.MrkdwnEscape(a.What), 3000), blocks
}

// closedBlocks is a post of the bot that takes no more clicks: the line it
// is read by and how it closed.
func closedBlocks(line, words string) (string, []block) {
	line = markdown.MrkdwnEscape(line)
	return cut(words+" "+line, 3000), []block{section(cut("*"+line+"*", sectionLimit)), contextLine(words)}
}

// followApprovals posts the approvals of a thread's assistant that wait and
// it has not posted yet, and shows how each posted one closed once it did.
// One that closed while no session ran shows that it no longer waits, after
// the first scan of a session found it closed and unheard of, and so does
// one of an assistant that is gone. A post Slack refuses for good is
// followed no more.
func (r *session) followApprovals(t tie, waiting []Approval, gone bool) {
	for _, a := range waiting {
		if a.Assistant != t.Assistant || slices.ContainsFunc(t.Approvals, func(p shown) bool { return p.ID == a.ID }) {
			continue
		}
		text, blocks := approvalBlocks(a)
		ts, err := r.send(t.Channel, t.Thread, "", text, blocks)
		if err != nil {
			log.Printf("slack: an approval of the assistant %s could not be posted: %v", t.Assistant, err)
			if !refused(err) {
				continue
			}
		}
		r.svc.mu.Lock()
		post := shown{ID: a.ID, TS: ts, Line: cut(a.What, headlineRunes)}
		r.svc.changeTie(t.key(), func(t *tie) { t.Approvals = append(t.Approvals, post) })
		r.svc.mu.Unlock()
		t.Approvals = append(t.Approvals, post)
	}
	for _, posted := range t.Approvals {
		if slices.ContainsFunc(waiting, func(a Approval) bool { return a.ID == posted.ID }) {
			continue
		}
		r.svc.mu.Lock()
		answer, heard := r.svc.closed.get(posted.ID)
		r.svc.mu.Unlock()
		words := closedWords[answer]
		switch {
		case heard && words != "":
		case r.first || gone:
			words = "No longer open."
		default:
			continue
		}
		if posted.TS != "" {
			text, blocks := closedBlocks(posted.Line, words)
			if _, err := r.send(t.Channel, "", posted.TS, text, blocks); err != nil {
				log.Printf("slack: an approval of the assistant %s could not be put in place: %v", t.Assistant, err)
				if !refused(err) {
					continue
				}
			}
		}
		r.svc.mu.Lock()
		r.svc.changeTie(t.key(), func(t *tie) {
			t.Approvals = slices.DeleteFunc(t.Approvals, func(p shown) bool { return p.ID == posted.ID })
		})
		r.svc.mu.Unlock()
	}
}

// approvalClicked settles an approval of the thread's assistant the way the
// page's dialog does. The first decision wins, on either side: a click on one
// that no longer waits is told so.
func (r *session) approvalClicked(in interaction, t tie, approve bool, id string) {
	if err := r.svc.apps.Decide(t.Assistant, id, approve); err != nil {
		r.ephemeral(t.Channel, in.User.ID, t.Thread, err.Error())
	}
	r.kicked()
}
