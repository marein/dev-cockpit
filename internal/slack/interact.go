package slack

import (
	"log"
	"slices"
	"strings"
)

// interaction is a click on a button of the bot, or a form of the bot sent,
// as Socket Mode hands it.
type interaction struct {
	Type string `json:"type"`
	Team struct {
		ID string `json:"id"`
	} `json:"team"`
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	TriggerID string `json:"trigger_id"`
	Container struct {
		ChannelID string `json:"channel_id"`
		MessageTS string `json:"message_ts"`
		ThreadTS  string `json:"thread_ts"`
	} `json:"container"`
	Message struct {
		TS       string `json:"ts"`
		ThreadTS string `json:"thread_ts"`
	} `json:"message"`
	Actions []struct {
		ActionID string `json:"action_id"`
		Value    string `json:"value"`
	} `json:"actions"`
	View struct {
		CallbackID      string `json:"callback_id"`
		PrivateMetadata string `json:"private_metadata"`
		State           struct {
			Values map[string]map[string]struct {
				Value string `json:"value"`
			} `json:"values"`
		} `json:"state"`
	} `json:"view"`
}

// interact acts on a click or a sent form. Only a member decides, the owner
// or a user they invited: anybody else who clicks a button of the bot is
// told so, in a note only they see, and nothing changes. A click on a post
// the bot no longer follows, of an assistant that is gone too, is told that
// it no longer waits.
func (r *session) interact(in interaction) {
	me := r.identity()
	if (in.Team.ID != "" && in.Team.ID != me.Team) || !slackID(in.User.ID) {
		return
	}
	o := r.svc.readOwner()
	by, member := o.may(in.User.ID, me.Team)
	switch in.Type {
	case "view_submission":
		if member && in.View.CallbackID == askForm {
			r.formSent(in)
		}
	case "block_actions":
		if len(in.Actions) != 1 || !slackID(in.Container.ChannelID) || !slackTS(in.Container.MessageTS) {
			return
		}
		action, value := in.Actions[0].ActionID, in.Actions[0].Value
		if action == requestOpen {
			return
		}
		thread := in.Container.ThreadTS
		if thread == "" {
			thread = in.Message.ThreadTS
		}
		if !member {
			r.ephemeral(in.Container.ChannelID, in.User.ID, thread, onlyMembers(o, me.Team))
			r.tellOnce("click:"+in.User.ID, "a click of "+in.User.ID+" decides nothing, only the clicks of members do")
			return
		}
		r.lookups = lookupsPerEvent
		switch {
		case action == requestApprove || action == requestDecline:
			r.requestClicked(in, by, action == requestApprove, value)
			return
		}
		t, ok := r.tieAt(in.Container.ChannelID, thread)
		approval := action == approvalApprove || action == approvalDecline
		posts, gone := t.Asks, "These questions are no longer open."
		if approval {
			posts, gone = t.Approvals, "This approval is no longer open."
		}
		switch {
		case !ok || !slices.ContainsFunc(posts, func(p shown) bool { return p.ID == value && p.TS == in.Container.MessageTS }):
			r.ephemeral(in.Container.ChannelID, in.User.ID, thread, gone)
		case approval:
			r.approvalClicked(in, t, action == approvalApprove, value)
		case action == askSend || action == askWords || strings.HasPrefix(action, askPick):
			r.askClicked(in, t, by, action, value)
		}
	}
}

// onlyMembers is what a click of anybody but a member hears.
func onlyMembers(o owner, team string) string {
	switch {
	case !o.in(team):
		return "Only the owner of this bot can decide, and it has none yet."
	case len(o.members(team)) > 1:
		return "Only <@" + o.User + "> and the people they invited can decide."
	}
	return "Only <@" + o.User + "> can decide."
}

// tieAt is the tie of a thread of this workspace.
func (r *session) tieAt(channel, thread string) (tie, bool) {
	key := tie{Team: r.identity().Team, Channel: channel, Thread: thread}.key()
	r.svc.mu.Lock()
	list, err := r.svc.readTies()
	r.svc.mu.Unlock()
	if err != nil {
		log.Printf("slack: the threads could not be read: %v", err)
		return tie{}, false
	}
	i := slices.IndexFunc(list, func(t tie) bool { return t.key() == key })
	if i < 0 {
		return tie{}, false
	}
	return list[i], true
}
