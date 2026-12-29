package render

import (
	"fmt"
	"html/template"
)

func docsAssistantsTopic() DocsTopic {
	return DocsTopic{
		Key:   "assistants",
		Title: "Assistants",
		Icon:  "ti-sparkles",
		Lead:  "Your own conversation partners, as many as you want, on every device.",
		Items: []DocsItem{
			{
				Title: "One place, always open",
				Desc:  `The sparkle <i class="ti ti-sparkles align-text-bottom" aria-hidden="true"></i> in the rail, the tab bar and the terminal switcher opens the assistant you looked at last, the list beside the thread, its watching aside behind the eye <i class="ti ti-eye align-text-bottom" aria-hidden="true"></i>, the memory behind the brain in the list's head, your message templates behind the template icon beside it. The filter above the assistants narrows the list and searches every message. A message's left stripe says who spoke: blue you, purple an answer, grey what the cockpit brings unasked. A long thread opens at its last 20 messages, scrolling up brings the earlier ones in place, 50 at a time, before you reach the top. The page holds 150 messages at most: those farthest from the screen leave it and come back as you scroll to them, <em>Jump to the end</em> brings the last ones, and the browser's find in page reaches only those it holds. A link in a message to a full <code>http</code> or <code>https</code> address opens in a new window, also in the installed app; a link within the cockpit stays in the page.`,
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
				Desc:     `Say remember that and it writes it down. The brain <i class="ti ti-brain align-text-bottom" aria-hidden="true"></i> in the list's head opens what it knows, to read and to correct, the pencil edits a memory in place. The add form and the edit save with <kbd>Ctrl</kbd>+<kbd>Enter</kbd> or <kbd>Cmd</kbd>+<kbd>Enter</kbd> from any field, <kbd>Enter</kbd> in the text starts a new line. The memory is shared, so what you tell one they all know.`,
			},
			{
				Title:    "Messages you send again and again",
				Tag:      "Templates",
				TagClass: "bg-blue-lt",
				Desc:     `The template icon <i class="ti ti-template align-text-bottom" aria-hidden="true"></i> beside the brain, and in the head of an assistant's editor tab, opens your templates, kept once for every assistant and read by none. A template is a title of up to 60 characters and a text of up to 32 KB, the most one message holds, kept as typed. They are sorted by title, the pencil edits one in place and the bin deletes it after a question. A placeholder in the text is <code>{{name}}</code>, or <code>{{name:default}}</code> with a default. Its name is up to 40 letters, digits, spaces, <code>_</code> or <code>-</code>, anything else stays text. The add form and the edit save with <kbd>Ctrl</kbd>+<kbd>Enter</kbd> or <kbd>Cmd</kbd>+<kbd>Enter</kbd> from any field, <kbd>Enter</kbd> in the text starts a new line, a refusal stands at its field with what you typed. The sheet loads them each time it opens, so a change from another device shows there.`,
			},
			{
				Title: "Insert a template",
				Keys:  []DocsKeys{{Caps: []string{"Ctrl", "Alt", "P"}}, {Caps: []string{"Cmd", "Option", "P"}}},
				Desc:  `The template icon <i class="ti ti-template align-text-bottom" aria-hidden="true"></i> at the right end of the message box, or the shortcut, opens your templates over the box: the three you inserted last first, marked <i class="ti ti-history align-text-bottom" aria-hidden="true"></i>, the others by title, in the same order on every device. A tap or a click on one, or <kbd>Enter</kbd> or <kbd>Tab</kbd>, inserts its text at the cursor, with a space before it where it would stick to a word, and sends nothing: you edit and send it yourself. A template with placeholders first shows one field per name with its default filled in, a name used twice is one field. <kbd>Enter</kbd> moves to the next field and inserts from the last, <kbd>Ctrl</kbd>+<kbd>Enter</kbd> or <kbd>Cmd</kbd>+<kbd>Enter</kbd> inserts from any field, <kbd>Esc</kbd> goes back to the list. A field left empty keeps its placeholder in the text. While the form is open, nothing else on the page takes the focus. Typing filters by title and text, on a phone a filter shows from eight templates on; the arrows move and <kbd>Esc</kbd> closes and leaves the message as it was. While the box holds text, <em>Save as template</em> opens the templates sheet's add form holding that text, the gear <i class="ti ti-settings align-text-bottom" aria-hidden="true"></i> opens the sheet, and with no template yet the picker offers to add one. It loads the templates each time it opens. In an assistant's editor tab the shortcut works while that tab is in front of the focused group.`,
			},
			{
				Title:    "Its files",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `The folder <i class="ti ti-folder align-text-bottom" aria-hidden="true"></i> in the assistant's head and <em>Files</em> in its row's menu open its workspace in the editor. <code>assistant-files</code> holds what it wrote, <code>user-upload</code> what was sent to it. Files, tabs, search, replace, preview, upload and download work as in a project. Git, comments, code navigation, terminals and Docker are off. Tabs and layout are kept per assistant and device. The files follow the disk, and a save never overwrites what the assistant, a coder or a guest wrote in the meantime. The cockpit writes <code>CLAUDE.md</code>, <code>AGENTS.md</code> and <code>cockpit</code> itself: they open read only, and a replacement or an upload leaves them out. The name and the arrow <i class="ti ti-arrow-left align-text-bottom" aria-hidden="true"></i> in the editor's head lead back to the conversation.`,
			},
			{
				Title:    "The Files tab",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     template.HTML(fmt.Sprintf(`The last tab of <em>Watching</em> lists the files of the workspace with their age. The list works like the one of <em>Changes</em>: a filter over the paths, and <i class="ti ti-folders align-text-bottom" aria-hidden="true"></i> switching between the tree by name and the flat list with the newest file first. Each device keeps its choice apart from the one of <em>Changes</em>. <code>user-upload</code> holds what was sent to the assistant. Folders excluded in the editor's search settings and the files the cockpit writes are left out. The list shows 500 files at a time and holds the newest %d, it says when there are more. A tap opens a file in place of the list, the arrow leads back to where you left it. A file that takes a moment is named while it loads, a tap on another one opens that one instead. Markdown is rendered, code is highlighted, pictures show, clips and sounds play. Select text of rendered Markdown to quote it. An HTML file shows as a page once you trust the assistant. The icon <i class="ti ti-file-code align-text-bottom" aria-hidden="true"></i> switches to its source. The answer counts in the editor too, a guest answers for their link, and Settings &rarr; Trust removes it. A PDF opens in the same viewer as in the editor. A page and a PDF keep their place when the assistant writes the file again. Another kind of file, or a text over %d MB, shows its facts and a download. The pencil <i class="ti ti-pencil align-text-bottom" aria-hidden="true"></i> edits a text in place. <em>Save</em> writes it and ends the edit, <kbd>Ctrl</kbd>+<kbd>S</kbd> or <kbd>Cmd</kbd>+<kbd>S</kbd> writes it and the edit goes on. If the file changed on disk, the save asks like the editor and overwrites nothing. Unsaved text stays when you change the tab or close the sheet, and leaving the page asks first. A right click, a long press or the menu key on a file offers open, download, rename and delete. In an open file the dots <i class="ti ti-dots-vertical align-text-bottom" aria-hidden="true"></i> offer download, rename and delete. The code icon <i class="ti ti-code align-text-bottom" aria-hidden="true"></i> opens the editor. The list and an open file follow the disk while the tab is on the screen, at the pace of <em>Check the disk every</em> under Settings &rarr; Editor. From the filter the arrow keys walk the list, left and right fold a folder, <kbd>Enter</kbd> opens a file.`, FilesMost, MaxFileShown>>20)),
			},
			{
				Title:    "Files in a message",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     template.HTML(fmt.Sprintf(`A link to a file of the workspace downloads it, also with spaces in its name. The eye <i class="ti ti-eye align-text-bottom" aria-hidden="true"></i> after the link opens the file in the <em>Files</em> tab, in an editor tab in the editor's sheet. Every text up to %d MB and every PDF has one, in an answer, a report, your message or a guest's, and on an attached file. An answer shows its eyes once it is complete. A click on the eye with <kbd>Ctrl</kbd> or <kbd>Cmd</kbd> opens the file in the editor in a new tab. An open file with unsaved text stays until you discard the text. The eye says so if the file was moved or deleted. A link to a file in <code>assistant-files</code> or <code>user-upload</code> says so too if the file was already gone when the message loaded, and opens it once it is back. A link with plain spaces or <code>%%20</code> in its path does neither. Pictures, clips and sounds show in the message itself.`, MaxFileShown>>20)),
			},
			{
				Title:    "Find what was said",
				Tag:      "Search",
				TagClass: "bg-blue-lt",
				Desc:     `The filter works the same in the list column and in the list sheet. It keeps the assistants whose row holds every word you type, in any order. Under them it lists the messages of every assistant that hold every word, the oldest too. They show newest first, at most 50, a line counts the rest. Each names the assistant, who spoke and when, and marks the words. Case is ignored per letter, so <code>SS</code> does not find <code>ß</code>. A click or a tap on a message opens its conversation there, however far back it lies. The list keeps its place and marks the open message. Every landing on a message, from the filter, a notification, a pin or a quote, marks it briefly. <kbd>Enter</kbd> opens the first assistant left, else the first message. The text stays until you change it.`,
			},
			{
				Title:    "Pictures, recordings and clips",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `Drop files onto the assistant or paste them into the message box; the paperclip <i class="ti ti-paperclip align-text-bottom" aria-hidden="true"></i> does the same. In the thread a picture loads as it comes into view, a recording or a clip once you play it.`,
			},
			{
				Title:    "View a picture or a clip",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `Tap or click a picture in the thread to open it over the page in full size. View <i class="ti ti-arrows-maximize align-text-bottom" aria-hidden="true"></i> under a clip opens the clip there and plays it. The clip in the thread still plays on its own controls. Next and previous go through the pictures and clips the thread shows, top to bottom. A clip pauses when you move on or close the viewer. On a phone, pinch or double tap to zoom, drag to pan and swipe sideways to the next one. A swipe down closes the viewer, a tap on a picture or beside a clip too. A tap on a clip and its bar belong to its player. With a mouse, the wheel or a click zooms, a drag pans and the arrow keys go to the next or previous one. A click on a clip belongs to its player, <kbd>Space</kbd> plays and pauses it. <kbd>Esc</kbd>, the close button <i class="ti ti-x align-text-bottom" aria-hidden="true"></i> or a click beside the picture or clip closes it. Back closes it too and leaves the thread where it was. The file name stands at the top, the download button <i class="ti ti-download align-text-bottom" aria-hidden="true"></i> saves the original. <kbd>Ctrl</kbd> or <kbd>Cmd</kbd> with a click on a picture opens the file in a new tab.`,
			},
			{
				Title:    "Edit a picture",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `Tap or click a picture in the tray, marked with a pencil <i class="ti ti-pencil align-text-bottom" aria-hidden="true"></i>, to edit it before you send it. The tools are at the bottom: pen <i class="ti ti-pencil align-text-bottom" aria-hidden="true"></i>, text <i class="ti ti-letter-t align-text-bottom" aria-hidden="true"></i>, arrow <i class="ti ti-arrow-up-right align-text-bottom" aria-hidden="true"></i>, rectangle <i class="ti ti-rectangle align-text-bottom" aria-hidden="true"></i> and crop <i class="ti ti-crop align-text-bottom" aria-hidden="true"></i>, next to the color and the size. With the text tool, tap where the text goes and type. The check <i class="ti ti-check align-text-bottom" aria-hidden="true"></i> or <kbd>Esc</kbd> places it, the move button <i class="ti ti-arrows-move align-text-bottom" aria-hidden="true"></i> drags it and the bin <i class="ti ti-trash align-text-bottom" aria-hidden="true"></i> deletes it. To crop, drag a frame and press Apply, <kbd>Esc</kbd> removes the frame. Two fingers zoom and pan. With a mouse, <kbd>Ctrl</kbd> or <kbd>Cmd</kbd> plus the wheel zooms and the wheel alone pans. Undo <i class="ti ti-arrow-back-up align-text-bottom" aria-hidden="true"></i> is <kbd>Ctrl</kbd>+<kbd>Z</kbd>, redo <i class="ti ti-arrow-forward-up align-text-bottom" aria-hidden="true"></i> is <kbd>Shift</kbd>+<kbd>Ctrl</kbd>+<kbd>Z</kbd>, with <kbd>Cmd</kbd> on a Mac. Save puts the result in the tray in place of the picture, as a new file with <code>-edited</code> in its name. The original is not sent. Close or <kbd>Esc</kbd> asks before it discards your edits.`,
			},
			{
				Title:    "Long text as a file",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `A paste into the message box longer than Settings &rarr; Assistants &rarr; Thread sets, 7500 characters by default, lands in the tray as a file named <code>pasted-text-</code> with date and time. So does one that would push the message over its limit. The box stays as it was. Switched off, a paste stays text.`,
			},
			{
				Title:    "Point at a file",
				Tag:      "Mention",
				TagClass: "bg-blue-lt",
				Desc:     `<kbd>@</kbd> at the start of a word in the message box lists the projects, worktrees included, and a picked project its files and folders, both narrowed as you type like the editor's palettes; picking a folder walks into it. The arrows move, <kbd>Enter</kbd> or <kbd>Tab</kbd> picks, <kbd>Esc</kbd> closes, and <kbd>Backspace</kbd> right after a folder's slash or the arrow <i class="ti ti-chevron-left align-text-bottom" aria-hidden="true"></i> goes up one folder, from the project's own folder back to the projects; on a phone tap a row. The first row before you type is the current folder, the project's or the one you walked into, and lands as its absolute path with a trailing slash; a file lands as its absolute path. An absolute path of a project's file links to that file in its project's editor, in your messages and in the answers, code included, and <code>:line</code>, <code>:line:column</code> or <code>:line-line</code> after it places the cursor; <kbd>Ctrl</kbd>, <kbd>Cmd</kbd> or <kbd>Shift</kbd> opens a new tab. An absolute path in the assistant's own workspace, or a path under <code>assistant-files/</code>, links to that file as a download or opens media in a new tab. Any other relative path, a bare name and a quoted path with a blank stay text, and an answer links once it is complete. The id of a running coder the assistant steers or steered, in full or its first eight characters, links to that coder.`,
			},
			{
				Title:    "Use a skill",
				Tag:      "Skills",
				TagClass: "bg-blue-lt",
				Desc:     `<kbd>/</kbd> at the start of the message box lists the skills of the assistant's coder, narrowed by name and description as you type. The arrows move. <kbd>Enter</kbd> or <kbd>Tab</kbd> inserts the skill name with a space and sends nothing. <kbd>Esc</kbd>, a space or a second <kbd>/</kbd> closes the list. On a phone, tap a row. The list reloads on every <kbd>/</kbd>, so a skill added under Settings shows right away. For Claude the list comes from the <code>claude</code> CLI: your own skills and commands, synced skills, skills of the workspace and of plugins, without the built-in ones. A plugin skill is called <code>plugin:skill</code> and is found by either part. After a plugin change, wait 5 seconds and type <kbd>/</kbd> again. When the CLI does not answer, the list shows only your skills folder. A <kbd>/</kbd> later in the message or after a space stays text.`,
			},
			{
				Title:    "Copy a code block",
				Tag:      "Code",
				TagClass: "bg-blue-lt",
				Desc:     `Tap or click <i class="ti ti-copy align-text-bottom" aria-hidden="true"></i> to the right of the code in a fenced code block to copy it, without the fence and the language. A check mark confirms the copy. While an answer is being written, the button copies the code so far. A guest of a shared link has the button too.`,
			},
			{
				Title:    "Quote a passage",
				Tag:      "Quote",
				TagClass: "bg-blue-lt",
				Desc:     `Select text inside one message to show Quote and Copy beside it with a mouse, or over the message box while there is no room beside it. On touch the button at the end of the message box turns into Quote while the selection stands. Press <kbd>Q</kbd> to quote it, or <kbd>Esc</kbd> to dismiss it. Tap or click the quote icon <i class="ti ti-quote align-text-bottom" aria-hidden="true"></i> in a message's head to quote the whole message, or the text selected inside it. On a narrow thread it stands in the dots menu. You quote text of a Markdown file open in the <em>Files</em> tab the same way, except while you edit the file. With a mouse the toolbar covers the file's head when there is no room beside the selection. On touch the Quote button stands at the foot of the file, or above the file when the phone's selection menu could cover it at the foot. While <em>Watching</em> covers the message box, a bar at the foot of the open file counts the quotes in the tray. <em>Answer</em> in the bar closes <em>Watching</em> and puts the cursor into the message box. Quotes of messages and files share one tray above the message box, up to 10 per message. A card names who spoke, or the file and its folder. A file directly in <code>assistant-files</code> shows no folder. The assistant gets the path of the file with the passage. If the file is gone when you send, the quote is still sent. Quotes sync across devices with the draft. Type a reply after a quote and quote again to pair that reply with the first quote. Tap or click <i class="ti ti-message-2 align-text-bottom" aria-hidden="true"></i> on a card to add or edit its reply. Quote several passages without typing between them to send one reply for all of them. Sent messages show each quote as a card at the top, with its own reply under it when set. Tap or click the card of a message to jump to the message and highlight the quoted passage. Earlier messages load as needed. Tap or click the card of a file to open the file in the <em>Files</em> tab and highlight the passage. The whole card is the target, except its buttons and its reply. Dragging over its text selects the text instead. If the tab holds an edit, it ends. The cockpit asks first if there is unsaved text. If the file is gone or no longer holds the passage, a message says so. A click on the file name in the card with <kbd>Ctrl</kbd> or <kbd>Cmd</kbd> opens the file in the editor in a new tab. Long quotes fold with <em>Show more</em> and <em>Show less</em>. Lines starting with <code>&gt;</code> in the box still show as a quote. A shared link shows the quote cards with jump and highlight. The guest can quote too if the assistant allows <em>Write</em>.`,
			},
			{
				Title:    "Pin a message",
				Tag:      "Pins",
				TagClass: "bg-blue-lt",
				Desc:     `Tap or click the pin <i class="ti ti-pin align-text-bottom" aria-hidden="true"></i> in a message's head to pin the message. Pinned, it turns orange <i class="ti ti-pinned align-text-bottom" aria-hidden="true"></i>. Tap or click it again to unpin. An answer still being written, or one that failed or stopped without text, has no pin. Pins are stored per assistant on the server and show on every device and tab at once. A shared link shows the pins and cannot change them.`,
			},
			{
				Title:    "Find a pinned message",
				Tag:      "Pins",
				TagClass: "bg-blue-lt",
				Desc:     `While an assistant has pins, a bar over its thread shows one of them. It starts at the newest, <em>Pin 1</em>. Tap or click the bar to scroll to its message. Earlier messages load as needed. When that message is already in view, a tap scrolls to the next older pin instead. After the oldest it starts again at the newest. The list <i class="ti ti-list align-text-bottom" aria-hidden="true"></i> at the bar's end shows every pin. Tap or click one to scroll to it. The bar then shows that pin. Unpin <i class="ti ti-pinned-off align-text-bottom" aria-hidden="true"></i> beside a pin removes it. A new pin shows in the bar at once. Unpinning the shown pin moves the bar to the next older one. A shared link shows the bar and the list without Unpin.`,
			},
			{
				Title:    "A narrow thread",
				Tag:      "Narrow",
				TagClass: "bg-secondary-lt",
				Desc:     `In a thread narrower than 30rem, a message head with two or more of Quote, Pin and Speak <i class="ti ti-volume align-text-bottom" aria-hidden="true"></i> folds them into <i class="ti ti-dots align-text-bottom" aria-hidden="true"></i>. Tap or click the dots to open them as a menu. An orange dot on them marks a pinned message. In the menu, Speak turns into Stop while the message plays.`,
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
				Desc:     `Use New assistant <i class="ti ti-message-plus align-text-bottom" aria-hidden="true"></i> to start another assistant. If you have more than one coder installed, choose which one answers. In a chat or a trigger, you can ask an assistant to start another with a name and a first message. You can also ask it to rename itself or another assistant, or to send a message to either. Assistants take these actions only when you ask. The recipient treats the message as yours and queues it if busy. Each assistant has its own thread and can steer its own coders. The list shows each assistant's name, how many coders it steers and the time of its last message. Use the row menu to rename, share or delete it. Deleting it also removes its thread and files.`,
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
				Desc:     `When the assistant needs a decision, its answer ends in an <code>ask</code> block, shown as questions with their options as buttons and a field under each for a note or an answer in your own words. <em>Pick one</em> beside a question means it takes one option, marked with a circle <i class="ti ti-circle-dot align-text-bottom" aria-hidden="true"></i>. A tap on another option moves the pick. <em>Pick one or more</em> means it takes several, marked with a box <i class="ti ti-square-check align-text-bottom" aria-hidden="true"></i>. Each option there toggles on its own. Tap a picked option again, or press <kbd>Space</kbd> on it, to take it back. What you picked and wrote is kept with the assistant until you send, so it stands the same after a reload and on your other devices. <em>Send answers</em> stays off until every question has an option or words, then sends the assistant each question with what you picked and wrote. <kbd>Ctrl</kbd>+<kbd>Enter</kbd> in a field or on an option sends too, <kbd>Enter</kbd> alone does not. Your message for it is one slim row that says you answered, the block keeps what you picked. Once sent, or once you wrote something else instead, the questions take nothing more. While the answer streams, and where a block is malformed, they show as plain text. On a shared link the guest answers them if the assistant allows <em>Write</em>, otherwise they are read only.`,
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
				Desc:     `A ring around the button beside the composer fills with how much of the coder's context window this assistant takes up, orange from 85 percent, red from 95. Its icon is the coder this assistant runs on. It moves once per answer and stays empty for a model whose window this cockpit does not know. Its menu picks this assistant's Chat, Checks and Triggers models, and the effort under each for a coder that takes a level. Empty Chat runs on the coder's start default, empty Checks and Triggers on the chat. An empty effort follows the same way, beside a model of its own it is the CLI's level.`,
			},
			{
				Title:    "Compact the conversation",
				Tag:      "Context",
				TagClass: "bg-blue-lt",
				Desc:     `The ring's menu says how full the context is where the ring shows it, and holds <em>Compact conversation</em> <i class="ti ti-fold align-text-bottom" aria-hidden="true"></i>. After a confirm the assistant replaces the turns so far with its own summary of them, which costs about one answer and cannot be undone. OpenCode keeps its latest turns as they are, Codex your messages, so a short conversation shrinks little. It is off before the first answer and while one runs. A line in the thread shows a dot running along its icon's edge while it compacts, then says the conversation was compacted, that there was nothing to compact, or why it was not. A message sent meanwhile waits and goes out after it, and a restart of the cockpit does not stop it. Copilot's ring shows the new size at once, the others stay dashed until the next answer reads it. An empty ring stays empty.`,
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
				Desc:     `Changes in your projects are not its job: it starts a coder for the task, briefs it, and steers it from the start. It also resumes, stops and deletes coders, creates and deletes projects, and manages project tags. A job is one coder, one task and one criterion that decides the task is done, and you can steer any coder yourself. A steered coder that finishes, asks something or stops moving buys a check; only done and blocked reach you, at fifty checks and eight hours per job. Exactly one assistant steers a coder. A check the coder refuses to start, not logged in, an unknown model or an effort its model does not take, closes the job as blocked and says why; any other failed check gets one more try.`,
			},
			{
				Title:    "Watching: projects, coders, triggers and files",
				Tag:      "Aside",
				TagClass: "bg-blue-lt",
				Desc:     `Beside the thread on a wide window, below that behind the eye <i class="ti ti-eye align-text-bottom" aria-hidden="true"></i>, stand four tabs: <em>Projects</em> its jobs work in, <em>Coders</em> it steers, <em>Triggers</em> it waits for and the <em>Files</em> of its workspace. Beside the thread its left edge drags its width, a double click resets it, and the width is kept on this device. The <em>Projects</em> badge counts the projects that need you, the <em>Coders</em> and <em>Triggers</em> badges what is open, the eye's badge open jobs and triggers together. A coder's icon is the one its terminal tab wears: purple while the job is open, red where it closed blocked or expired, else green while the coder runs and grey once it stopped, with a dot running along its edge while the coder or a check works and the blue dot on news. A trigger's icon is purple while it stands, with the dot while it reacts, red where it ended without arriving, grey where it is over or paused. A badge beside its name says Paused, Done or Expired. Its fold holds what the coder was sent, what it is measured against, the last report and until when it runs, and a stopped coder's row resumes it instead of opening it. Of the rows that are over a tab shows the newest five, <em>and N older</em> the rest. The aside comes back as you left it, per assistant on this device, in its editor tab too: the open tab at its scroll, a project opened in <em>Projects</em> with its section, the lists unfolded in it, the filter, folded folders and shown files of each list of its <em>Changes</em> and the scroll of the cards behind it, the unfolded rows, the older projects, and in <em>Files</em> the filter, folded folders and shown files of the list, its scroll and the open file at its own. It shows once it stands there, after 2 seconds at the latest, and a spinner holds its place while the wait passes 300 ms. The editor's sheet opens at the top, and a change made there stores the top as the scroll. A project that is gone falls back to the cards, a section to <em>Reviews</em>. What <em>and N older</em> shows is not kept.`,
			},
			{
				Title:    "Fold Watching",
				Tag:      "Desktop",
				TagClass: "bg-secondary-lt",
				Desc:     `On a wide window <i class="ti ti-layout-sidebar-right-collapse align-text-bottom" aria-hidden="true"></i> at the end of the thread's head folds <em>Watching</em> away, the thread takes its width. Folded, <i class="ti ti-layout-sidebar-right-expand align-text-bottom" aria-hidden="true"></i> in the same place counts open jobs and triggers and brings <em>Watching</em> back at its width, on its tab and at its scroll. The fold is kept on this device for every assistant. On a narrower window the eye <i class="ti ti-eye align-text-bottom" aria-hidden="true"></i> opens <em>Watching</em> as a sheet.`,
			},
			{
				Title:    "Projects: where its jobs work",
				Tag:      "Aside",
				TagClass: "bg-blue-lt",
				Desc:     `<em>Projects</em> is the first tab, with a card per project a job of the assistant names, open or closed. A card stands first with a red edge, <em>Needs you</em> and the reason when the pipeline of its branch failed or the assistant's newest job there is blocked or expired, then come the cards with an open job. A card shows the branch with the commits ahead and behind, what <em>Changes</em> counts and the uncommitted files, the forge's change request and pipeline with a retry where the forge allows one, the open review threads and the assistant's coders there; a stopped coder's row resumes it. The name leads to the project's row on the projects page, <em>Open in the editor</em> <i class="ti ti-code align-text-bottom" aria-hidden="true"></i> to its editor, on the card and over an opened project. The change request and the pipeline open on the forge in a new tab. The page opens without waiting for git, a card reads <em>reading git…</em> until its working copy is read. Jobs, the forge and line comments update the cards and an open project at once, git at the interval of <em>Look for changes every</em> in the editor's Git settings.`,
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
				Desc:     `A grey message is a note nobody asked for: a check's report, a trigger answer, or the result of a compose run or an approval request. It shows a headline and the result. A short result stands whole. A long one shows its first words, as many as a phone notification holds. Notes arrive folded. Kinds switched on under Settings &rsaquo; Assistants &rsaquo; Thread arrive unfolded, on every device. The chevron <i class="ti ti-chevron-down align-text-bottom" aria-hidden="true"></i> or a tap on the first words folds and unfolds a note. While an answer streams they wait in a bar above the composer and land under the finished answer without moving the page. Your next message tells the assistant how many arrived since its last answer.`,
			},
			{
				Title:    "It reacts to events",
				Tag:      "Triggers",
				TagClass: "bg-blue-lt",
				Desc:     `A trigger hangs the assistant onto an event: a job closing done, blocked or expired, a coder ending its turn or asking, a cron schedule, the pipeline of a project on a forge passing, failing or ending, a review comment on its change request, see Forges. Job closed covers all three job ends and Coder signals both coder signals. The reaction runs on its own, never in the conversation, and its answer is pushed into the thread marked <i class="ti ti-bolt align-text-bottom" aria-hidden="true"></i> and notified, unless its first line is NOTHING. New trigger <i class="ti ti-plus align-text-bottom" aria-hidden="true"></i> over the Triggers tab makes one, with an optional name the row and the notification then read by. Its form starts on Schedule, the other events stand below it in groups; Open coder, Change, Pause or Resume, and Remove stand under a row, without Change and Pause under a done or expired one. Change moves everything but the event. A trigger may run on a model and an effort of its own, picked in its form; empty means the assistant's Triggers pick, else its chat. A trigger stands until you remove it unless you give it an expiry, any number of minutes, hours or days, or make it a one shot, and one that names several terminals fires on any of them or waits for all of them. Events that arrive while a batch window is open or a reaction runs wait for the next reaction: it reads up to 20 of them with their text, what waits behind those is read by the reaction after, and past 40 waiting events the rest is counted by headline, without its text. A one shot has one reaction, which counts everything behind its 20 that way. A schedule carries the time zone its wall clock times are read in, which stands beside its crontab fields on the row and is what the next tick is shown in; picking another one in the form is also what the next schedule then starts on. Around a daylight saving changeover a schedule follows the wall clock: a time the spring change skips falls out that day, an hour the autumn change repeats fires twice.`,
			},
			{
				Title:    "Pause a trigger",
				Tag:      "Triggers",
				TagClass: "bg-blue-lt",
				Desc:     `<em>Pause</em> <i class="ti ti-player-pause align-text-bottom" aria-hidden="true"></i> under a trigger's row pauses it, <em>Resume</em> <i class="ti ti-player-play align-text-bottom" aria-hidden="true"></i> in the same place resumes it. ` + docsPause + ` An assistant uses <code>trigger-pause</code> and <code>trigger-resume</code>. Guests of a shared link do not see the pause.`,
			},
			{
				Title:    "A script decides whether the task starts",
				Tag:      "Triggers",
				TagClass: "bg-blue-lt",
				Desc:     `<em>Condition</em> in the form of a trigger is None, Script or AI. Script takes a whole script, its first line names the interpreter. The field starts with an example that runs as it stands. Below it stands an example of the input for the picked event. The script runs before the task, in the task's directory, for at most 60 seconds. It reads a JSON object on stdin. Its <code>events</code> is always a list, also for one event. <code>jq -r '.events[] | .headline'</code> prints the headlines. <code>lastRun</code> is just before the last run began whose task finished without an error, in UTC, and missing before the first one. New fields may be added, so a script should ignore what it does not know. Text on stdout starts the task and is passed on to it. No text, or NOTHING as the first line, does not start it. Any exit other than 0 is a failure: the task does not start, and you get one message with the end of stderr. The next message comes only after the condition worked again or was changed. A one shot stands until its condition lets the task start. The row of the trigger shows whether the condition runs, its last result and when it ran. A failure is red and shows the last line of stderr. An assistant sets a script with <code>trigger-new --condition-script</code>. A global trigger takes a condition the same way. Guests of a shared link see no condition.`,
			},
			{
				Title:    "An AI decides whether the task starts",
				Tag:      "Triggers",
				TagClass: "bg-blue-lt",
				Desc:     `AI under <em>Condition</em> takes a question, like “Does the comment ask for a change?”. The AI reads the question and the JSON a script gets. If the JSON is too long for a prompt, its longest texts are cut. The AI has the instructions, the directory and the rights of the task. <em>Same as task</em> runs it on the task's model. With a cheap model a no costs little. Any text it writes starts the task and is passed on to it. No text, or NOTHING as the first line, does not start it. An error of the model or the coder is a failure, reported like one of a script. The AI may run for two hours and counts toward <em>Checks at once</em>. What it spends counts where the task's runs count. Another coder of a global trigger sets model and effort back to <em>Same as task</em>. An assistant sets an AI with <code>trigger-new --condition-ai</code>, <code>--condition-model</code> and <code>--condition-effort</code>.`,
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
				Desc:     `A compose command marked to ask first, an assistant's delete of a project, a coder, an assistant or project tags, a tag merge, its write of the worktree post script and its writes on a forge, a run of failed jobs again, a new change request, a publish of line comments and a reply on or resolve of a review thread, wait for your <em>Approve</em> in a dialog on every page, which names the action, the assistant or global trigger asking and what it acts on: the stack and the project with the command line and its directory, the project with its path and the worktree projects it takes along, the coder and its project, the assistant, the tags with their color and projects, the new script, or the pipeline, change request, comments or thread with branch, forge and project, an assistant or a coder with its short id; every value shows whole, a long text or script in a box that scrolls, one beyond 64 KiB its first 64 KiB with a note that the run takes all of it, a link opens in a new tab. A delete says first what it removes. An assistant deleting several of one kind asks once for all of them, listed one per line, and the note names what went and what failed and why. Nothing runs before it. <em>Approve</em> runs it as things stand then, and anything gone meanwhile fails it; <em>Deny</em>, half an hour without an answer or a restart decline it, and a restart in the middle of an approved action reports it as failed. Either way a grey note lands in the assistant's thread or on the trigger's page, and it rings you only when nobody decided or the approved action failed. <em>Approve</em> with <em>Don't ask again for this kind</em> ticked, or its switch under Settings &rsaquo; Approvals, turns that question off for every assistant and global trigger.`,
			},
			{
				Title:    "Tool approvals",
				Tag:      "Approval",
				TagClass: "bg-blue-lt",
				Desc:     `A Claude or Codex assistant's call of a tool that needs approval, like a Slack connector, waits for you in the same dialog, which shows the tool and its input as it will run. For Codex that is every MCP and connector tool. <em>Approve</em> runs it; <em>Deny</em>, 5 minutes without an answer or a restart deny it, and the turn goes on. <em>Always allow this tool</em> lets that tool run without asking for every assistant and global trigger, its <em>Remove</em> under Settings &rsaquo; Approvals makes it ask again.`,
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
