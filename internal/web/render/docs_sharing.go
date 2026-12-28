package render

func docsSharingTopic() DocsTopic {
	return DocsTopic{
		Key:      "sharing",
		Title:    "Sharing",
		Icon:     "ti-share",
		Lead:     "Open projects and assistants to somebody without a login, read only unless you allow more.",
		LinkURL:  "/settings/sharing",
		LinkText: "Open sharing",
		Items: []DocsItem{
			{
				Title: "Create a link",
				Desc:  `Settings &rarr; Sharing lists every link with its name, what it opens and its expiry. A project that allows <em>Comment</em> carries <i class="ti ti-message-circle align-text-bottom" aria-hidden="true"></i>, an assistant that allows <em>Write</em> carries <i class="ti ti-send align-text-bottom" aria-hidden="true"></i>, and an expiry less than a day away is marked. <em>New link</em> asks for a name, what the link <em>Opens</em>, picked from one searchable list of projects and assistants, and the expiry in minutes, hours or days, at most 30 days. Each pick stands below the list at once with its kind, its name, a cross that takes it off and a switch, <em>Comment</em> for a project, <em>Write</em> for an assistant, off at first. <em>Create link</em> shows the link once, <em>Copy</em> puts it on the clipboard. The link uses the address you opened the cockpit at. <em>Share</em> in a project's or an assistant's menu opens New link with it picked.`,
			},
			{
				Title: "Change a link",
				Desc:  `<em>Edit</em> on a link's row lists what it opens. Each project has a <em>Comment</em> switch, each assistant a <em>Write</em> switch, and each entry a cross that removes it. <em>Add</em> picks more from the same list, each joins the rest at once with its switch. A number in the expiry counts from the save, an empty one keeps the expiry. <em>Save</em> applies everything at once. The guest gets what you added under the same link, also on a page already open. A link keeps at least one entry, <em>Revoke</em> ends it after asking. The name cannot be changed.`,
			},
			{
				Title: "What the guest sees",
				Desc:  `Each project's editor with every file, <code>.env</code> and ignored files included, search, git diff, history and blame, and code navigation, also into the sources of a dependency or a standard library as a read only tab. The line comment threads unfolded under their lines with a click on the line number, the forge's review threads read only. The project's path on this host through <em>absolute</em> on <em>Copy path</em>. <em>Switch project</em> moves between the link's projects in the same tab. Every coder and shell of these projects live, also those started later, with the copy view, the steered mark without the assistant's name and the working ring. The projects' containers with their state and logs. On a wide screen, the status line with the server's CPU, RAM and disk, the addresses of the running stacks of the link's projects and the version. On a project the guest saves, types, commits, starts and stops nothing, and comments only where the link allows it. A guest never resizes a terminal, changes its theme, reads your news or changes what you opened last.`,
			},
			{
				Title: "A guest's comments",
				Desc:  `On a project that allows <em>Comment</em>, the guest adds line comments with a click on a line number or through the line's menu and project comments in <em>Line comments</em>, replies to every thread except the forge's review threads, which stay read only for them, edits and deletes the notes written through their own link, resolves and reopens the threads they opened, deletes a thread only while every note of it is theirs, and reads yours and those of other links. Each of their notes carries the link's name, and each new comment or reply is news for you. You edit and delete every note outside the forge's review threads, a guest's keeps its name. Once <em>Comment</em> is taken away, the project leaves the link or the link ends, the guest's next write is refused. A page that is still open keeps its controls until a reload.`,
			},
			{
				Title: "An assistant on a link",
				Desc:  `The guest reads its conversation the way you do, from its last 20 messages back 50 at a time as they scroll up, 150 at most in the page at a time, and the answer while it is written, under <em>Assistants</em> in the same tab as the link's projects. Beside it stands its <em>Watching</em> as on your page, read only, a project card leading into the share only where the link grants the project. Its <em>Files</em> tab lists the files of the workspace with filter and download, and is read only too unless the assistant allows <em>Write</em>. The eye after a file in a message opens it there. <code>CLAUDE.md</code>, <code>AGENTS.md</code> and <code>cockpit</code> stay yours, its memory is in them. The working ring shows as on your page: for a turn on its row, in the switcher and in the phone's head, with the tool at work in the answer, and for a check or a reaction on its row in <em>Watching</em>. Every running coder it steers or steered stands among the terminals, live with the copy view, unless another assistant steers it now. A stopped coder is gone. Links in the chat and the lists stay inside the link when it opens their target: a project's file or editor when the project is on it, a coder when the link shows it. Any other cockpit path in a message stays text. A link with a host stays as it is, on the cockpit's own host it leads to the login. Its memory, approvals and speech stay yours. Without <em>Write</em> the guest sees neither the context ring nor the model picks. Every guest sees the model named on an answer. In <em>Watching</em> the guest cannot steer or release a coder, or add, change or remove a trigger. They write to the assistant only where the link allows it.`,
			},
			{
				Title: "Which assistants are shared",
				Desc:  `An assistant on a link shows <i class="ti ti-share align-text-bottom" aria-hidden="true"></i> on its row, and the same icon in its head opens Settings &rarr; Sharing. Both disappear once no link opens the assistant. A guest never sees them.`,
			},
			{
				Title: "A guest's messages",
				Desc:  `On an assistant that allows <em>Write</em>, the guest has a message box under the conversation. <kbd>Enter</kbd> sends, on touch only the send button does. A message starts a turn, or waits while one runs. The assistant reads that the guest speaks as you, so the guest can have it run anything it can run on this host, its commands and coders included. Approvals stay yours. Each message carries the link's name with <i class="ti ti-share align-text-bottom" aria-hidden="true"></i>, in the thread and in what the assistant reads, and is news for you. The guest quotes messages and Markdown files from the <em>Files</em> tab and answers open questions the way you do. The first answer sent counts. After a restart of the cockpit, a guest's quote of a deleted file is refused unless a message in the thread already quotes that file. <em>Don't send</em> takes back a waiting message sent through the guest's own link. The stop button shows while an answer to messages of that link alone is being written, and while a compaction started through that link runs. The thread tells you who stopped it. <kbd>@</kbd> lists the link's projects, and a picked project its files and folders. On a link without a project it lists nothing. <kbd>/</kbd> lists the same skills as on your page. The box has no templates. The guest's unsent words, quotes and picked answers stay in their browser, and yours never reach the guest. Once <em>Write</em> is taken away, the assistant leaves the link or the link ends, the guest's next write is refused and what they typed stays. On a page that is still open the message box stays until a reload.`,
			},
			{
				Title: "A guest's files",
				Desc:  `On an assistant that allows <em>Write</em>, the guest attaches files the way you do: with <i class="ti ti-paperclip align-text-bottom" aria-hidden="true"></i>, by paste or by a drop on the page, each up to the size you can attach. A long paste becomes a file from the length set in <em>Settings &rarr; Assistants &rarr; Thread</em>. A tap on an attached picture opens the picture editor. After a reload or a return to the conversation the picture stays attached but can no longer be edited. The send button stays off until every file is uploaded. A file still uploading when the guest leaves the conversation or reloads the page is not attached, uploaded ones stay. No link opens a file before its message is sent, and no <em>Files</em> tab lists it. An unsent file is deleted after 60 to 90 minutes, a message that still names it is refused. A sent file lies in the assistant's workspace. It shows in the message and in the <em>Files</em> tab for you and for every guest of the assistant, and opens or downloads from there. In the <em>Files</em> tab and in the editor's preview an HTML file runs as a page, scripts included, once you trust the assistant. It loads the style files, scripts and pictures beside it. Your answer counts for every file of the workspace, also for one a guest sends later. A guest answers for their link. Settings &rarr; Trust lists your answers and those of guests and removes them. Opened at its own address, a file that could run a script, like HTML or SVG, runs none, also one the assistant wrote. An HTML page then shows for you without the style files and pictures beside it.`,
			},
			{
				Title: "A guest's context ring",
				Desc:  `On an assistant that allows <em>Write</em>, the guest has the context ring beside the message box. It shows how full the context is. In its menu the guest picks the models and efforts for Chat, Checks and Triggers. A pick applies to the assistant, so to your messages too. You and the guest see each other's picks without a reload. A model name the guest types is not added to the coder's list. <em>Compact conversation</em> asks for a confirm, as on your page. It is off before the first answer and while an answer or a compaction runs. Once <em>Write</em> is taken away, the assistant leaves the link or the link ends, the next pick is refused and the menu goes back to the models it showed before. <em>Compact conversation</em> is refused too.`,
			},
			{
				Title: "A guest edits files",
				Desc:  `On an assistant that allows <em>Write</em>, the guest edits, renames and deletes files in the <em>Files</em> tab with the same controls as you. That covers every file listed there, yours and those of other guests included. You and every guest see a change without a reload. If somebody else changed the file after the guest opened it, the save writes nothing and asks the guest, as it asks you. If somebody deleted it, the save writes nothing and the typed text stays. The guest cannot give a file a hidden name or one a coder reads as settings or instructions, like <code>CLAUDE.local.md</code> or <code>opencode.json</code>, and cannot rename a file in a hidden folder. <code>CLAUDE.md</code>, <code>AGENTS.md</code> and <code>cockpit</code> never show there and cannot be changed or replaced. The guest cannot create a file there, a new one is sent with a message. The editor of the workspace stays yours. Once <em>Write</em> is taken away, the assistant leaves the link or the link ends, the next save, rename or delete is refused and the typed text stays.`,
			},
			{
				Title: "When a link ends",
				Desc:  `At its expiry, when you revoke it, and when its last project or assistant is gone, deleted in the cockpit or removed from disk. A deletion in the cockpit takes the project or assistant off every link as soon as it starts, even if the deletion then fails. An ended link, and a project or assistant that is not on it, answer like a page that does not exist. Links are not part of a backup.`,
			},
			{
				Title:    "Only from the browser",
				Tag:      "Assistant",
				TagClass: "bg-secondary-lt",
				Desc:     `An assistant cannot create or change a link. The local API refuses it, so no assistant can share itself.`,
			},
		},
	}
}
