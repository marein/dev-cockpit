package render

func docsAssistantsTopic() DocsTopic {
	return DocsTopic{
		Key:   "assistants",
		Title: "Assistants",
		Icon:  "ti-sparkles",
		Lead:  "Your own conversation partners, as many as you want, on every device.",
		Items: []DocsItem{
			{
				Title: "One place, always open",
				Desc:  `The sparkle <i class="ti ti-sparkles align-text-bottom" aria-hidden="true"></i> in the rail, the tab bar and the terminal switcher opens the assistant you looked at last, the list beside the thread, its watching aside behind the eye <i class="ti ti-eye align-text-bottom" aria-hidden="true"></i>, the memory behind the brain in the list's head, your message templates behind the bolt beside it. A message's left stripe says who spoke: blue you, purple an answer, grey what the cockpit brings unasked. A long thread opens at its last 20 messages, <em>Show earlier messages</em> above them brings the 50 before in place, each press the next 50. A link in a message to a full <code>http</code> or <code>https</code> address opens in a new window, also in the installed app; a link within the cockpit stays in the page.`,
			},
			{
				Title: "Fold the side panels",
				Desc:  `On a desktop the button at the foot of the list <i class="ti ti-chevrons-left align-text-bottom" aria-hidden="true"></i> and at the foot of <em>Watching</em> <i class="ti ti-chevrons-right align-text-bottom" aria-hidden="true"></i> folds that panel to a narrow strip, and the thread takes its width. The button at the foot of the strip opens it again, at the width and the place it had. Each panel stays folded or open on this device, a guest of a shared link folds alike. The phone's sheets and the editor's assistant tab do not fold.`,
			},
			{
				Title:    "It sees the cockpit",
				Tag:      "Live state",
				TagClass: "bg-blue-lt",
				Desc:     `Ask what is running, what is waiting for you, or what happened while you were away: it reads the coders, the shells, the projects and the unread notifications. It types into a coder too, a prompt or the keys a dialog needs; a shell it can only read.`,
			},
			{
				Title:    "It remembers you",
				Tag:      "Memory",
				TagClass: "bg-blue-lt",
				Desc:     `Say remember that and it writes it down. The brain <i class="ti ti-brain align-text-bottom" aria-hidden="true"></i> in the list's head opens what it knows, to read and to correct. The memory is shared, so what you tell one they all know.`,
			},
			{
				Title:    "Messages you send again and again",
				Tag:      "Templates",
				TagClass: "bg-blue-lt",
				Desc:     `The bolt <i class="ti ti-message-bolt align-text-bottom" aria-hidden="true"></i> beside the brain, and in the head of an assistant's editor tab, opens your templates, kept once for every assistant and read by none. A template is a title of up to 60 characters and a text of up to 32 KB, the most one message holds, kept as typed. They are sorted by title, the pencil edits one in place and the bin deletes it after a question. The sheet loads them each time it opens, so a change from another device shows there.`,
			},
			{
				Title: "Insert a template",
				Keys:  []DocsKeys{{Caps: []string{"Ctrl", "Alt", "P"}}, {Caps: []string{"Cmd", "Option", "P"}}},
				Desc:  `The template icon <i class="ti ti-template align-text-bottom" aria-hidden="true"></i> at the right end of the message box, or the shortcut, opens your templates over the box: the three you inserted last first, marked <i class="ti ti-history align-text-bottom" aria-hidden="true"></i>, the others by title, in the same order on every device. A tap or a click on one, or <kbd>Enter</kbd> or <kbd>Tab</kbd>, inserts its text at the cursor, with a space before it where it would stick to a word, and sends nothing: you edit and send it yourself. Typing filters by title and text, on a phone a filter shows from eight templates on; the arrows move and <kbd>Esc</kbd> closes and leaves the message as it was. While the box holds text, <em>Save as template</em> opens the templates sheet's add form holding that text, the gear <i class="ti ti-settings align-text-bottom" aria-hidden="true"></i> opens the sheet, and with no template yet the picker offers to add one. It loads the templates each time it opens. In an assistant's editor tab the shortcut works while that tab is in front of the focused group.`,
			},
			{
				Title:    "Pictures, recordings and clips",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `Drop files onto the assistant or paste them into the message box; the paperclip <i class="ti ti-paperclip align-text-bottom" aria-hidden="true"></i> does the same. In the thread a picture loads as it comes into view, a recording or a clip once you play it.`,
			},
			{
				Title:    "Long text as a file",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `A paste into the message box longer than Settings &rarr; General sets, 7500 characters by default, lands in the tray as a file named <code>pasted-text-</code> with date and time. So does one that would push the message over its limit. The box stays as it was. Switched off, a paste stays text.`,
			},
			{
				Title:    "Point at a file",
				Tag:      "Mention",
				TagClass: "bg-blue-lt",
				Desc:     `<kbd>@</kbd> at the start of a word in the message box lists the projects, worktrees included, and a picked project its files and folders, both narrowed as you type like the editor's palettes; picking a folder walks into it. The arrows move, <kbd>Enter</kbd> or <kbd>Tab</kbd> picks, <kbd>Esc</kbd> closes, and <kbd>Backspace</kbd> right after a folder's slash or the arrow <i class="ti ti-chevron-left align-text-bottom" aria-hidden="true"></i> goes up one folder, from the project's own folder back to the projects; on a phone tap a row. The first row before you type is the current folder, the project's or the one you walked into, and lands as its absolute path with a trailing slash; a file lands as its absolute path. An absolute path of a project's file links to that file in its project's editor, in your messages and in the answers, code included, and <code>:line</code>, <code>:line:column</code> or <code>:line-line</code> after it places the cursor; <kbd>Ctrl</kbd>, <kbd>Cmd</kbd> or <kbd>Shift</kbd> opens a new tab. A relative path, a bare name and a quoted path with a blank stay text, and an answer links once it is complete. The id of a running coder the assistant steers or steered, in full or its first eight characters, links to that coder.`,
			},
			{
				Title:    "Quote a passage",
				Tag:      "Quote",
				TagClass: "bg-blue-lt",
				Desc:     `Selecting text inside one message shows Quote <i class="ti ti-quote align-text-bottom" aria-hidden="true"></i>, beside the selection with a mouse, above the message box on touch. Quote inserts the selection as plain text in <code>&gt;</code> lines at the end of the message box, a list with its bullets and numbers, followed by an empty line and the cursor. The sent message shows it as a quote. A selection across two messages or outside them shows no Quote.`,
			},
			{
				Title:    "Talk to it",
				Tag:      "Voice",
				TagClass: "bg-blue-lt",
				Desc:     `With an empty message box the button beside it is the microphone <i class="ti ti-microphone align-text-bottom" aria-hidden="true"></i>: hold it and it records, release and what you said is transcribed and sent. With Auto-submit recordings off in Settings &rsaquo; Assistants &rsaquo; Voice, the transcript is inserted at the end of the message box instead. Slide left while holding to cancel, slide up to keep recording without holding, then the trash <i class="ti ti-trash align-text-bottom" aria-hidden="true"></i> discards and the send <i class="ti ti-send align-text-bottom" aria-hidden="true"></i> sends, with Auto-submit off the check <i class="ti ti-check align-text-bottom" aria-hidden="true"></i> inserts. A click keeps recording without holding too, <kbd>Alt</kbd> twice does the same from anywhere, <kbd>Esc</kbd> discards, and with anything typed or attached the button is the plain send. With Auto-submit off, a finger held on that send or <kbd>Alt</kbd> twice still records and inserts the transcript. German and English both work without a language setting. The first recording waits once while the cockpit builds the container.`,
			},
			{
				Title:    "It talks back",
				Tag:      "Voice",
				TagClass: "bg-blue-lt",
				Desc:     `The speaker <i class="ti ti-volume align-text-bottom" aria-hidden="true"></i> on an answer or a report reads it aloud, code blocks left out, in the language it is written in. Voice mode <i class="ti ti-volume align-text-bottom" aria-hidden="true"></i> in the assistant's head reads every finished answer on its own, per device. Settings &rsaquo; Assistants &rsaquo; Voice picks how each engine runs.`,
			},
			{
				Title:    "As many as you want",
				Tag:      "Side by side",
				TagClass: "bg-blue-lt",
				Desc:     `The new-assistant button <i class="ti ti-message-plus align-text-bottom" aria-hidden="true"></i> starts another one, asking which coder answers when more than one is installed. Ask an assistant to start one, with a name and a first message, or to prompt one that already runs, itself included, in its chat or in the task of a trigger, and it does: the message goes in as if you had sent it, answered at once or waiting in the queue while that one is busy. It never does either on its own idea. Each keeps its own thread and its own steered coders and they all stay live. Its row says the name, how many coders it holds and when it last spoke; its menu renames, shares and deletes it, thread and files included.`,
			},
			{
				Title:    "Say the next thing right away",
				Tag:      "Queue",
				TagClass: "bg-blue-lt",
				Desc:     `A message sent while an answer is on its way waits instead of being refused: it stands in the thread marked Waiting, Don't send takes it back, and everything waiting goes out as one when the answer arrives. The queue is that assistant's alone.`,
			},
			{
				Title:    "Answer its questions",
				Tag:      "Ask",
				TagClass: "bg-blue-lt",
				Desc:     `When the assistant needs a decision, its answer ends in an <code>ask</code> block, shown as questions with their options as buttons and a field under each for a note or an answer in your own words. Tap an option, tap it again to take it back. A question the assistant wrote with <code>- [ ]</code> options takes several picks, each option toggles on its own. What you picked and wrote is kept with the assistant until you send, so it stands the same after a reload and on your other devices. <em>Send answers</em> stays off until every question has an option or words, then sends the assistant each question with what you picked and wrote. <kbd>Ctrl</kbd>+<kbd>Enter</kbd> in a field sends too. Your message for it is one slim row that says you answered, the block keeps what you picked. Once sent, or once you wrote something else instead, the questions take nothing more. While the answer streams, and where a block is malformed, they show as plain text. A shared link shows them read only.`,
			},
			{
				Title:    "Put the list in your own order",
				Tag:      "Sorting",
				TagClass: "bg-blue-lt",
				Desc:     `Drag a row where you want it, on a phone by its grip <i class="ti ti-grip-vertical align-text-bottom" aria-hidden="true"></i>. The order is kept on the server, so it comes back after a reload and on every other device, and an answer moves nobody.`,
			},
			{
				Title: "Step through the assistants",
				Keys:  []DocsKeys{{Caps: []string{"Ctrl", "Tab"}}, {Caps: []string{"Ctrl", "Shift", "Tab"}}},
				Desc:  `Steps through the list in the order it stands in and wraps at either end.`,
			},
			{
				Title: "Start a new assistant",
				Keys:  []DocsKeys{{Caps: []string{"Ctrl", "T"}}, {Caps: []string{"Cmd", "T"}}},
				Desc:  `Opens the new assistant control <i class="ti ti-message-plus align-text-bottom" aria-hidden="true"></i> in the list's head on its first coder, <kbd>Enter</kbd> starts one.`,
			},
			{
				Title: "Delete the open assistant",
				Keys:  []DocsKeys{{Caps: []string{"Ctrl", "Shift", "X"}}},
				Desc:  `Asks first, like Delete in its row's menu.`,
			},
			{
				Title:    "Swipe to the next assistant",
				Tag:      "Touch",
				TagClass: "bg-blue-lt",
				Desc:     `On a phone swipe left or right on the conversation to go to the next or the previous assistant in the list, wrapping at both ends, and a pill names the one you would land on. Up and down stays scrolling. The swipe steps aside while text is selected, after a long press, in the message box and on a code block that scrolls sideways.`,
			},
			{
				Title:    "How full one is",
				Tag:      "Context",
				TagClass: "bg-blue-lt",
				Desc:     `A ring around the button beside the composer fills with how much of the coder's context window this assistant takes up, orange from 85 percent, red from 95. Its icon is the coder this assistant runs on. It moves once per answer and stays empty for a model whose window this cockpit does not know. Its menu picks this assistant's Chat, Checks and Triggers models. Empty Chat runs on the coder's start default, empty Checks and Triggers on the chat.`,
			},
			{
				Title:    "Compact the conversation",
				Tag:      "Context",
				TagClass: "bg-blue-lt",
				Desc:     `The ring's menu says how full the context is and holds <em>Compact conversation</em> <i class="ti ti-fold align-text-bottom" aria-hidden="true"></i>. After a confirm the assistant replaces the turns so far with its own summary of them, which costs about one answer and cannot be undone. OpenCode keeps its latest turns as they are, Codex your messages, so a short conversation shrinks little. It is off before the first answer and while one runs. A line in the thread shows a dot running along its icon's edge while it compacts, then says the conversation was compacted, that there was nothing to compact, or why it was not. A message sent meanwhile waits and goes out after it, and a restart of the cockpit does not stop it. Copilot's ring shows the new size at once, the others stay dashed until the next answer reads it.`,
			},
			{
				Title:    "What it may do",
				Tag:      "Tools",
				TagClass: "bg-blue-lt",
				Desc:     `It has the tools of a coder: reading and searching, writing files, running commands, fetching a page from the web. It belongs to no project, and its files stay in a workspace of its own. A finished answer notifies like any other news and names which assistant answered.`,
			},
			{
				Title:    "It hands work over and steers it",
				Tag:      "Jobs",
				TagClass: "bg-blue-lt",
				Desc:     `Changes in your projects are not its job: it starts a coder for the task, briefs it, and steers it from the start. It also resumes, stops and deletes coders, and creates and deletes projects. A job is one coder, one task and one criterion that decides the task is done, and you can steer any coder yourself. A steered coder that finishes, asks something or stops moving buys a check; only done and blocked reach you, at fifty checks and eight hours per job. Exactly one assistant steers a coder. A check the coder refuses to start, not logged in or an unknown model, closes the job as blocked and says why; any other failed check gets one more try.`,
			},
			{
				Title:    "Watching: projects, coders and triggers",
				Tag:      "Aside",
				TagClass: "bg-blue-lt",
				Desc:     `Beside the thread on a wide window, below that behind the eye <i class="ti ti-eye align-text-bottom" aria-hidden="true"></i>, stand three tabs: <em>Projects</em> its jobs work in, <em>Coders</em> it steers and <em>Triggers</em> it waits for. Beside the thread its left edge drags its width, a double click resets it, and the width is kept on this device. The <em>Projects</em> badge counts the projects that need you, the other two what is open, the eye's badge open jobs and triggers together. A coder's icon is the one its terminal tab wears: purple while the job is open, red where it closed blocked or expired, else green while the coder runs and grey once it stopped, with a dot running along its edge while the coder or a check works and the blue dot on news. A trigger's icon is purple while it stands, with the dot while it reacts, red where it ended without arriving, grey where it is over. Its fold holds what the coder was sent, what it is measured against, the last report and until when it runs, and a stopped coder's row resumes it instead of opening it. Of the rows that are over a tab shows the newest five, <em>and N older</em> the rest. The aside comes back as you left it, per assistant on this device, in its editor tab too: the open tab at its scroll, a project opened in <em>Projects</em> with its section, the lists unfolded in it, the filter, folded folders and shown files of each list of its <em>Changes</em> and the scroll of the cards behind it, the unfolded rows and the older projects. It shows once it stands there, after 2 seconds at the latest, and a spinner holds its place while the wait passes 300 ms. The editor's sheet opens at the top, and a change made there stores the top as the scroll. A project that is gone falls back to the cards, a section to <em>Reviews</em>. What <em>and N older</em> shows is not kept.`,
			},
			{
				Title:    "Projects: where its jobs work",
				Tag:      "Aside",
				TagClass: "bg-blue-lt",
				Desc:     `<em>Projects</em> is the first tab, with a card per project a job of the assistant names, open or closed. A card stands first with a red edge, <em>Needs you</em> and the reason when the pipeline of its branch failed or the assistant's newest job there is blocked or expired, then come the cards with an open job. A card shows the branch with the commits ahead and behind, what <em>Changes</em> counts and the uncommitted files, the forge's change request and pipeline with a retry where the forge allows one, the open review threads and the assistant's coders there; a stopped coder's row resumes it. The name leads to the project's row on the projects page, <em>Open in the editor</em> <i class="ti ti-code align-text-bottom" aria-hidden="true"></i> to its editor, on the card and over an opened project. The change request and the pipeline open on the forge in a new tab. Jobs, the forge and line comments update the cards and an open project at once, git at the interval of <em>Look for changes every</em> in the editor's Git settings.`,
			},
			{
				Title:    "A project's reviews",
				Tag:      "Aside",
				TagClass: "bg-blue-lt",
				Desc:     `A card's review line opens the project on <em>Reviews</em>, its changes line on <em>Changes</em>, a switch picks between them, and <em>Projects</em> <i class="ti ti-chevron-left align-text-bottom" aria-hidden="true"></i> leads back. The field on top of <em>Reviews</em> makes a project comment with <em>Add</em>, <kbd>Ctrl</kbd>+<kbd>Enter</kbd> or <kbd>Cmd</kbd>+<kbd>Enter</kbd>. The new comment is scrolled into view in the list and marked briefly, a refusal stands under the field, which keeps the text. The fields of the view grow with their text up to 35% of the window's height, then scroll with the caret's line in view. <em>Reviews</em> lists the project comments, then the line comment threads, the forge's and the <em>local</em> ones, with their notes. On a thread of the forge <em>Reply</em> and <em>Resolve</em> write on the forge, on a local one <em>Reply</em>, <em>Resolve</em> and <em>Reopen</em> write as the editor's thread does; <kbd>Ctrl</kbd>+<kbd>Enter</kbd> or <kbd>Cmd</kbd>+<kbd>Enter</kbd> sends a reply. The pencil <i class="ti ti-pencil align-text-bottom" aria-hidden="true"></i> on a note of a local thread edits it in place as the editor does, in <em>Reviews</em> and under a diff's line, and its new text shows in both and in the editor. The bin <i class="ti ti-trash align-text-bottom" aria-hidden="true"></i> in a local thread's head or on a reply's line deletes it after a confirm, as the editor does, a thread with its replies. <em>Hand off</em> puts a line naming the thread into the message box and sends nothing, <em>Publish as review</em> or <em>Publish</em> posts your unpublished comments, see Forges.`,
			},
			{
				Title:    "A project's changes",
				Tag:      "Aside",
				TagClass: "bg-blue-lt",
				Desc:     `<em>Changes</em> lists the uncommitted files against <code>HEAD</code> on top, then the pair the editor's compare starts on: its counts since the split, its files and its commits. Both lists of files work like the editor's changes: a filter over the paths with its count of hits and clear button, and <i class="ti ti-folders align-text-bottom" aria-hidden="true"></i> switching between the tree, folders first with single folders merged into one row, each counting its files and folding, and the flat list with the largest change first. The tree is the default, each device keeps its own choice apart from the editor's. A long list shows 500 files at a time, <em>Show 500 more</em> adds the next ones; the arrow keys walk the rows from the filter, <kbd>Enter</kbd> unfolds a file. <em>from</em> picks the base of the branch in the editor's revision picker, which searches branches, remotes, tags and commits as you type and takes a name or hash as typed with <kbd>Enter</kbd>, for every device and the editor's compare too, <i class="ti ti-restore align-text-bottom" aria-hidden="true"></i> returns to the suggestion, see Compare from the editor. A guest sees the base and cannot pick it. A file unfolds its diff, drawn like the editor's inline diff; a binary or deleted file, one that is no regular file and one over the diff limit of Settings &rsaquo; Editor &rsaquo; Git show a line instead. The diff's line numbers mark the file's line comments as in the editor: pressing a marked one unfolds its threads under the line as <em>Reviews</em> shows them, pressing another opens a field that <em>Add</em>, <kbd>Ctrl</kbd>+<kbd>Enter</kbd> or <kbd>Cmd</kbd>+<kbd>Enter</kbd> makes a line comment. It unfolds under its line, scrolled into view and marked briefly, a refusal stands under the field. Threads and the field stay inside the diff's width, a thread's quoted line wraps. A fold of unchanged lines names the threads it hides. <em>Open in the editor</em> opens the file in the editor's compare, an uncommitted one in the commit view. A commit opens the editor's compare with its first parent; a root commit opens nothing. A project without its own repository has no <em>Changes</em>.`,
			},
			{
				Title:    "A note: the cockpit speaks",
				Tag:      "Notes",
				TagClass: "bg-blue-lt",
				Desc:     `A grey message is one nobody asked for, a check's report or the answer a trigger pushed. Both read the same way: the headline, under it the result and nothing else, standing as it is when it is short and behind the first words, as many as a notification on a phone carries, with the rest on a tap when it is longer. While an answer streams they wait in a bar above the composer and land under the finished answer without moving the page. Your next message tells the assistant how many arrived since its last answer.`,
			},
			{
				Title:    "It reacts to events",
				Tag:      "Triggers",
				TagClass: "bg-blue-lt",
				Desc:     `A trigger hangs the assistant onto an event: a job closing done, blocked or expired, a coder ending its turn or asking, a cron schedule, the pipeline of a project on a forge passing, failing or ending, a review comment on its change request, see Forges. Job closed covers all three job ends and Coder signals both coder signals. The reaction runs on its own, never in the conversation, and its answer is pushed into the thread marked <i class="ti ti-bolt align-text-bottom" aria-hidden="true"></i> and notified, unless its first line is NOTHING. New trigger <i class="ti ti-plus align-text-bottom" aria-hidden="true"></i> over the Triggers tab makes one, with an optional name the row and the notification then read by; Open coder, Change and Remove stand under every row, and Change moves everything but the event. A trigger may run on a model of its own, picked in its form; empty means the assistant's Triggers pick, else its chat model. A trigger stands until you remove it unless you give it an expiry, any number of minutes, hours or days, or make it a one shot, and one that names several terminals fires on any of them or waits for all of them. Events that arrive while a batch window is open or a reaction runs wait for the next reaction: it reads up to 20 of them with their text, what waits behind those is read by the reaction after, and past 40 waiting events the rest is counted by headline, without its text. A one shot has one reaction, which counts everything behind its 20 that way. A schedule carries the time zone its wall clock times are read in, which stands beside its crontab fields on the row and is what the next tick is shown in; picking another one in the form is also what the next schedule then starts on. Around a daylight saving changeover a schedule follows the wall clock: a time the spring change skips falls out that day, an hour the autumn change repeats fires twice.`,
			},
			{
				Title:    "Worktrees",
				Tag:      "Git",
				TagClass: "bg-blue-lt",
				Desc:     `An assistant lists a project's worktrees and makes new ones, named <code>&lt;project&gt;-&lt;branch&gt;</code>. The worktree post script runs in it, the assistant reads its output. It reads the post script and replaces it once you approve.`,
			},
			{
				Title:    "Compose commands",
				Tag:      "Docker",
				TagClass: "bg-blue-lt",
				Desc:     `An assistant runs a project's compose commands in the background, and each end lands as a grey note in its thread that rings you: done or failed, with exit code, output tail and a link to the run, and after a start or a restart that went through, the addresses the stack answers on as links. It picks the command by its intent, the icon it carries in Settings &rsaquo; Docker, and asks you when that leaves a choice. A command marked to ask first starts only once you approve it, see Approvals. Your own Cancel rings nobody.`,
			},
			{
				Title:    "Approvals",
				Tag:      "Approval",
				TagClass: "bg-blue-lt",
				Desc:     `A compose command marked to ask first, an assistant's delete of a project, a coder or an assistant, its write of the worktree post script and its writes on a forge, a run of failed jobs again, a new change request, a publish of line comments and a reply on or resolve of a review thread, wait for your <em>Approve</em> in a dialog on every page, which names the action, the assistant asking and what it acts on: the stack and the project with the command line and its directory, the project with its path and the worktree projects it takes along, the coder and its project, the assistant, the new script, or the pipeline, change request, comments or thread with branch, forge and project, an assistant or a coder with its short id; every value shows whole, a long text or script in a box that scrolls, one beyond 64 KiB its first 64 KiB with a note that the run takes all of it, a link opens in a new tab. A delete says first what it removes. An assistant deleting several of one kind asks once for all of them, listed one per line, and the note names what went and what failed and why. Nothing runs before it. <em>Approve</em> runs it as things stand then, and anything gone meanwhile fails it; <em>Deny</em>, half an hour without an answer or a restart decline it, and a restart in the middle of an approved action reports it as failed. Either way a grey note lands in the assistant's thread, and it rings you only when nobody decided or the approved action failed. <em>Approve</em> with <em>Don't ask again for this kind</em> ticked, or its switch under Settings &rsaquo; Assistants &rsaquo; Approvals, turns that question off for every assistant.`,
			},
			{
				Title:    "Tool approvals",
				Tag:      "Approval",
				TagClass: "bg-blue-lt",
				Desc:     `A Claude or Codex assistant's call of a tool that needs approval, like a Slack connector, waits for you in the same dialog, which shows the tool and its input as it will run. For Codex that is every MCP and connector tool. <em>Approve</em> runs it; <em>Deny</em>, 5 minutes without an answer or a restart deny it, and the turn goes on. <em>Always allow this tool</em> lets that tool run without asking for every assistant, its <em>Remove</em> under Settings &rsaquo; Assistants &rsaquo; Approvals makes it ask again.`,
			},
			{
				Title:    "Steer and release where the coder is",
				Tag:      "Ownership",
				TagClass: "bg-blue-lt",
				Desc:     `A steered coder's icon turns purple wherever it shows, and its tooltip names the assistant steering it. From a tablet's width up the coder's header and its pane header show that assistant after the coder's name, with the sparkles, and a click on it there opens its thread; on a desktop its row in the list names it too. Where room runs short the assistant's name is cut before the coder's. Steer and release sit where the coder is listed: its tab's context menu (on a phone behind the three dots of its row), its pane header, its chip, its picker row and tab in the editor; while it is steered that menu also holds the assistant's name with the sparkles, which opens its thread. On a phone a tap on the purple mark in the coder's header opens the same entry. All of it follows steer, release, a rename and a delete of the assistant without a reload. The dialog asks which assistant the reports go to once there is more than one.`,
			},
		},
	}
}
