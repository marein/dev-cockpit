package render

func docsTelegramTopic() DocsTopic {
	return DocsTopic{
		Key:      "telegram",
		Title:    "Telegram",
		Icon:     "ti-brand-telegram",
		Lead:     "Talk to the assistants from Telegram, one topic per assistant in your direct message with a bot.",
		Intro:    `Each developer makes their own bot at BotFather and sets it up under Settings &rarr; Messengers &rarr; Telegram. The bot reaches only this cockpit.`,
		LinkURL:  "/settings/messengers/telegram",
		LinkText: "Open settings",
		Items: []DocsItem{
			{
				Title: "Setup",
				Desc:  `The tab has four steps. The step to do stands open, a done step folds to one line, a tap on its chevron opens it. <em>Open BotFather</em> opens BotFather in Telegram. Send <code>/newbot</code> there and pick a name and a username that ends in bot. BotFather answers with the token. In BotFather's Mini App, open the bot and turn on <em>Threaded Mode</em>, so each assistant gets a topic of its own. The cockpit asks Telegram for new messages, so it needs no public address and no open port.`,
			},
			{
				Title: "Token",
				Desc:  `<em>Connect</em> stores the token and starts polling. The page never shows the token again. An empty field keeps the token that is set. A token Telegram refuses is marked at its field, and the bot stops until the token is saved again. One bot serves one cockpit. Telegram lets one program at a time read a bot's messages. While another one reads them, the tab says so and the cockpit tries again. A bot with a webhook gets no messages here, the bot step says so: delete the webhook, then <em>Check again</em>. When Telegram reports Threaded Mode off, the bot step shows <em>Update</em>. A lost connection comes back by itself, also after a restart. A single lost poll does not show in the tab. <em>Remove</em> asks first, stops polling at once and forgets the token. Without a token nothing of Telegram runs. The token is readable by your user only and stays out of a backup, so do the owner, the coder and the topics.`,
			},
			{
				Title: "Owner",
				Desc:  `Until an owner is bound the bot answers nobody. <em>Make a link</em> shows a link to the bot that binds once, within ten minutes. Open it on the device you use Telegram on and press <em>Start</em>. The bot tells you that you own it now. The link is kept in memory only, a restart drops it. The cockpit stores your Telegram user id only and reads your name from Telegram. <em>Unbind</em> asks first, tells you and unties the topics in your direct message with the bot. Then the bot answers nobody until an owner is bound again. Messages of anybody else start nothing.`,
			},
			{
				Title: "Coder",
				Desc:  `<em>Coder</em> sets the coder a new assistant runs on, out of the coders <em>New</em> on the assistants page offers. <em>Ask every time</em> is the default: a message that starts a new assistant waits, the bot asks in its topic with a button per coder, and a tap starts the assistant on that coder with the message as its first. A later message in that topic starts nothing, the bot asks to pick the coder first and send it again. A fixed coder asks nothing. While a fixed coder is not installed, the bot asks and the step says so. With one coder installed the bot never asks. The message waits through a restart, and a second tap starts nothing. <em>Bring to Telegram</em> keeps the assistant's coder.`,
			},
			{
				Title: "Topics",
				Desc:  `A message in the main chat of the direct message starts a new assistant, on the coder the Coder step sets. The bot opens a topic named after the message and answers there. A message in a topic goes to its assistant. A message in a topic without an assistant, one you made or one a delete freed, starts a new assistant there. An eyes reaction marks your message while the turn runs, and the topic shows the bot typing. Everything the assistant posts lands in its topic: answers, job reports, trigger answers, notes and compactions. A message typed in the cockpit shows there as <em>Written in the cockpit</em>, one written in Slack as <em>Written in Slack</em>, a guest's as <em>Written by</em> the link's name <em>through a shared link</em>. The quotes of a message stand above its text, each with its reply. Long quotes are cut. A quote of a file names the file's path.`,
			},
			{
				Title: "Formatting",
				Desc:  `Markdown arrives as Telegram's formatting: bold, italic, code, links and quotes. Headings turn bold, lists get bullets, tables and code blocks arrive as preformatted text. A long answer is split between paragraphs, each message below Telegram's limit of 4096 characters. A message Telegram refuses formatted is sent again as plain text. When Telegram asks the bot to wait, it waits that long. Nothing is sent twice, and what came during a restart follows after it, in order.`,
			},
			{
				Title: "Who wrote it",
				Desc:  `A message from Telegram reaches the assistant with a line naming Telegram, a direct message and the sender. In the thread on the page the sender shows with the Telegram mark in place of <em>You</em>.`,
			},
			{
				Title: "Files",
				Desc:  `Files sent with a message reach the assistant as attachments, within the page's size limit. The files of an album go as one message. Telegram hands a bot files up to 20 MB, a larger one is named in the topic and stays behind. Files attached to a message in the cockpit or in Slack follow it into the topic, up to ten. The line <em>Files not sent</em> names the others, like an empty or deleted one. JPEG, PNG and WebP pictures arrive as photos, other files as documents. A picture between 10 and 50 MB turns all pictures of its message into documents. A file an answer links inside the assistant's workspace, like <code>assistant-files/plan.md</code>, follows the answer into the topic, also with spaces in its name, as photos where all of them are such pictures up to 10 MB, else as documents. A link out of the workspace, also through a symlink, sends nothing. Telegram takes up to 50 MB from a bot, a larger file stays in the cockpit and the topic names it.`,
			},
			{
				Title: "Voice messages",
				Desc:  `A voice message is transcribed with <em>Speech to text</em> under Settings &rarr; Assistants &rarr; Voice, and the assistant gets only the words, marked as a transcript. The message head on the page shows <i class="ti ti-microphone align-text-bottom" aria-hidden="true"></i>. While <em>Speech to text</em> is off, or when the transcript fails, the assistant gets the recording as a file with one line that says why.`,
			},
			{
				Title: "Questions",
				Desc:  `Questions at the end of an answer show in the topic with a button per option and <em>Send answers</em>. A tap picks an option, a second tap on a multiple choice question takes it back. Picks are kept like on the page, and both sides show them. A question with a long option lists its options above the buttons. <em>Send answers</em> sends what the page's <em>Send answers</em> sends. A message in the topic answers in your own words, the questions then read <em>Not answered</em>. Answered on either side, the message shows the answers and its buttons go.`,
			},
			{
				Title: "Approvals",
				Desc:  `An approval of the assistant, like a delete, a forge write or a compose command, shows in its topic with <em>Approve</em> and <em>Decline</em>. It is the same approval as the page's dialog, the first decision wins. One too long for a Telegram message, or with a value cut at 64 KiB, offers only <em>Decline</em> there. The topic shows how it closed. One that waited through a restart reads <em>Expired</em>.`,
			},
			{
				Title: "Who decides",
				Desc:  `Only your taps count. Anybody else gets a short note. So does a tap on questions or an approval that is no longer open.`,
			},
			{
				Title: "Lost topics",
				Desc:  `Telegram may hand a message typed in a topic without its topic. The cockpit then takes it for a message of the main chat and opens a topic for a new assistant, it never posts into another assistant's topic. The log notes it once. When Telegram answers that a topic does not exist, the cockpit unties it, and a new message there starts a new assistant.`,
			},
			{
				Title: "In the cockpit",
				Desc:  `An assistant tied to a topic shows <i class="ti ti-brand-telegram align-text-bottom" aria-hidden="true"></i> on its row, and the same icon in its head opens the topic in Telegram. Anybody can open that link, but the topic opens for you alone. Deleting the assistant frees the topic: its questions and approvals there show they closed, and a new message starts a new assistant.`,
			},
			{
				Title: "In the assistant's menu",
				Desc:  `The menu of an assistant, on its row and in the editor, holds the Telegram items while Telegram is set up. <em>Open in Telegram</em> opens its topic. <em>Bring to Telegram</em> opens a new topic in your direct message with the bot, named after the assistant, with a message that links the assistant's page. From then on everything the assistant posts lands there. Nothing written before goes to Telegram. An assistant has one topic at most, and a Slack thread beside it gets its posts too. <em>Untie from Telegram</em> asks first. The topic gets a last note, its questions and approvals close, and a new message there starts a new assistant. While Telegram is not connected or has no owner, the menu says so.`,
			},
			{
				Title:    "Only from the browser",
				Tag:      "Assistant",
				TagClass: "bg-secondary-lt",
				Desc:     `An assistant cannot read or change the Telegram tab, and cannot tie or untie an assistant. The local API refuses it.`,
			},
		},
	}
}
