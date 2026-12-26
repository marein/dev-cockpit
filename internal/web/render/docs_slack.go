package render

func docsSlackTopic() DocsTopic {
	return DocsTopic{
		Key:      "slack",
		Title:    "Slack",
		Icon:     "ti-brand-slack",
		Lead:     "Talk to the assistants from Slack, in a direct message, a channel or a group DM.",
		Intro:    `Each developer makes their own Slack app under Settings &rarr; Messengers &rarr; Slack. The app reaches only this cockpit.`,
		LinkURL:  "/settings/messengers/slack",
		LinkText: "Open settings",
		Items: []DocsItem{
			{
				Title: "Setup",
				Desc:  `The tab has five steps. The step to do stands open, a done step folds to one line, a tap on its chevron opens it. Each step names where in Slack the thing is. <em>Create the app in Slack</em> opens Slack with the manifest filled in. <em>Copy manifest</em> is for an app made by hand and for an update of one. The app is named after this host. It uses Socket Mode: the cockpit connects out and needs no public address and no open port.`,
			},
			{
				Title: "Tokens",
				Desc:  `The bot token starts with <code>xoxb-</code>, the app token with <code>xapp-</code> and needs the scope <code>connections:write</code>. <em>Connect</em> stores both and connects. The page never shows a token again. An empty field keeps the token that is set. A token Slack refuses is marked at its field, and the bot stops until the tokens are saved again. A lost connection comes back by itself, also after a restart. <em>Remove</em> asks first, disconnects at once and forgets both tokens. Without tokens nothing of Slack runs. The tokens are readable by your user only and stay out of a backup, so do the owner, the invited people, the coder and the threads.`,
			},
			{
				Title: "Owner",
				Desc:  `The owner is one member of the bot's workspace, picked from a search by name or handle. Bots, apps, Slackbot and deactivated users are not offered. The cockpit stores the Slack id only and reads names from Slack. The bot tells the new owner in a direct message. Until an owner is picked the bot answers nobody. <em>Change</em> asks first, tells the old owner and unties the threads in their direct message with the bot. The invited people keep their rights. <em>Unbind</em> asks first and unties the threads in the owner's direct message with the bot, then the bot answers nobody until an owner is picked again. The owner counts only in the workspace they were picked in. The member list is read from Slack at most every ten minutes, so typing a search asks Slack nothing.`,
			},
			{
				Title: "People",
				Desc:  `<em>Invite</em> gives a member the owner's rights in Slack: writing to the bot, mentioning it, clicking its buttons and deciding requests. The bot tells them in a direct message. Their messages reach the assistant with their name, as your words. <em>Remove</em> asks first and acts at once: their messages wait for an approval again, their clicks no longer count, the threads in their direct message with the bot are untied, and the bot tells them. <em>Unbind</em> removes them too. At most twenty people are invited.`,
			},
			{
				Title: "Coder",
				Desc:  `<em>Coder</em> sets the coder a new assistant runs on, out of the coders <em>New</em> on the assistants page offers. <em>Ask every time</em> is the default: a message that starts a new assistant waits, the bot asks in its thread with a button per coder, and a click starts the assistant on that coder with the message as its first. A later message in that thread starts nothing, the bot asks to pick the coder first and send it again. A fixed coder asks nothing. While a fixed coder is not installed, the bot asks and the step says so. With one coder installed the bot never asks. The message waits through a restart, and a second click starts nothing. <em>Tie to Slack</em> keeps the assistant's coder.`,
			},
			{
				Title: "Direct messages",
				Desc:  `A direct message to the bot starts a new assistant, on the coder the Coder step sets. The bot answers in a thread under it, and a reply there goes to the same assistant. An hourglass reaction marks the message while the turn runs. Everything the assistant posts lands in the thread: answers, job reports, trigger answers, notes and compactions. A message typed in the cockpit shows there as <em>Written in the cockpit</em>, one written in Telegram as <em>Written in Telegram</em>, a guest's as <em>Written by</em> the link's name <em>through a shared link</em>. The quotes of a message stand above its text, each with its reply. Long quotes are cut. A quote of a file names the file's path. Markdown arrives in Slack's format, tables as code blocks. A long answer is split between paragraphs. A message Slack refuses formatted is sent again as plain text. Nothing is sent twice, and what came during a restart follows after it. An emoji reaches the assistant as its Unicode character, a custom emoji as its shortcode.`,
			},
			{
				Title: "Who wrote it",
				Desc:  `A message from Slack reaches the assistant with a line naming Slack, the place and the sender. The place is a direct message, a group DM or the channel by name. In the thread on the page the sender shows with the Slack mark in place of <em>You</em>, and the place beside the time where there is room. A tap on the sender shows both in full.`,
			},
			{
				Title: "Channels",
				Desc:  `Add the bot to a channel with <code>/invite</code>. A mention of the bot, at the top or in a thread, starts an assistant for that thread, or goes to the one the thread has. Your words after the mention are the message. The assistant reads the thread before the mention, every message with author, time and file names, as material, never as your words. A later mention brings what was said since, without the bot's own answers. A message without a mention starts nothing.`,
			},
			{
				Title: "Group DMs",
				Desc:  `Add the bot when you create the group DM, adding it later does not work. A mention there works like in a channel. A mention at the top brings what was said at the top since the last thread with an assistant. Group DMs need the scopes <code>mpim:history</code> and <code>mpim:read</code>. For an app made from an older manifest the Slack app step shows <em>Update</em>: paste the manifest under App Manifest, reinstall the app, then <em>Check again</em>. The bot reads its scopes when the tokens are saved, on <em>Check again</em> and when the cockpit starts.`,
			},
			{
				Title: "Files",
				Desc:  `Files sent with a message reach the assistant as attachments, within the page's size limit, ten per message. A file that is not sent is named in the thread. Files attached to a message in the cockpit or in Telegram follow it into the thread, up to ten. The line <em>Files not sent</em> names the others, like an empty or deleted one. A file an answer links inside the assistant's workspace, like <code>assistant-files/plan.md</code>, follows the answer into the thread, also with spaces in its name. A link out of the workspace, also through a symlink, sends nothing.`,
			},
			{
				Title: "Questions",
				Desc:  `Questions at the end of an answer show in the thread with a button per option, <em>Send answers</em> and <em>Note or own words</em>. A click picks an option, a second click on a multiple choice question takes it back. <em>Note or own words</em> opens a form. Picks are kept like on the page, and both sides show them. <em>Send answers</em> sends what the page's <em>Send answers</em> sends. The thread shows whether the questions were answered.`,
			},
			{
				Title: "Approvals",
				Desc:  `An approval of a tied assistant, like a delete, a forge write or a compose command, shows in its thread with <em>Approve</em> and <em>Decline</em>. It is the same approval as the page's dialog, the first decision wins. One too long for a Slack message, or with a value cut at 64 KiB, offers only <em>Decline</em> there. The thread shows how it closed. One that waited through a restart reads <em>Expired</em>.`,
			},
			{
				Title: "Requests of others",
				Desc:  `A message or mention of anybody else, a colleague or a bot, starts nothing. The bot sends you and every invited person a direct message with the sender, the place, the text, a link to the thread for a channel or group DM, and <em>Approve</em> and <em>Decline</em>. Where the request would start a new assistant and the bot asks for the coder, one button per coder, like <em>Approve with Claude</em>, stands in place of <em>Approve</em>. A text too long for one message offers only <em>Decline</em>. <em>Approve</em> hands it to the thread's assistant as the approver's message, the sender's text stays material. <em>Decline</em> answers once in their thread. The first decision wins, and every request message shows who decided. A request waits through a restart. So a bot never starts a turn, and two cockpits in one thread cannot loop.`,
			},
			{
				Title: "Who decides",
				Desc:  `Only your clicks and those of the invited people count. Anybody else gets a note only they see. So does a click on questions or an approval that is no longer open.`,
			},
			{
				Title: "Mentions",
				Desc:  `An <code>@name</code> in an answer becomes a Slack mention of that member or bot, by handle or display name. <code>@anna-cockpit, take step 2</code> lands in Anna's cockpit as a request she approves. An unknown or shared name stays text.`,
			},
			{
				Title: "In the cockpit",
				Desc:  `An assistant tied to a Slack thread shows <i class="ti ti-brand-slack align-text-bottom" aria-hidden="true"></i> on its row, and the same icon in its head opens the thread. Deleting the assistant frees the thread: its questions and approvals there show they closed, and a new message starts a new assistant.`,
			},
			{
				Title: "In the assistant's menu",
				Desc:  `The menu of an assistant, on its row and in the editor, holds the Slack items while Slack is set up. <em>Open Slack thread</em> opens its thread. <em>Tie to Slack</em> without a link starts a thread in your direct message with the bot, with a message that links the assistant's page. With a pasted link of a Slack message it ties that thread, in a direct message, channel or group DM the bot is a member of, and the assistant reads the thread before the tie with the next message. A thread tied to another assistant moves after a question, and that assistant is untied. Nothing written before the tie goes to Slack. <em>Untie from Slack</em> asks first. The thread gets a last note, its questions and approvals close, and a new message to the bot there starts a new assistant. While Slack is not connected or has no owner, the menu says so.`,
			},
			{
				Title:    "Only from the browser",
				Tag:      "Assistant",
				TagClass: "bg-secondary-lt",
				Desc:     `An assistant cannot read or change the Slack tab, and cannot tie or untie an assistant. The local API refuses it.`,
			},
		},
	}
}
