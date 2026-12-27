package render

// docsPause says what a pause does, for an assistant's trigger and a global one.
const docsPause = `A paused trigger starts neither its condition nor its task. What happens during the pause is lost for good. Events that wait for the next run are dropped. A run that has begun finishes and delivers its answer. A paused trigger still expires, and you can still change it. It keeps its place in the list, turns grey and says Paused. After the resume it reacts to what happens from then on, a schedule at its next time. A pipeline, a review comment or a coder signal from just before the resume may still arrive. A done or expired trigger cannot be paused.`

func docsTriggersTopic() DocsTopic {
	return DocsTopic{
		Key:      "triggers",
		Title:    "Global triggers",
		Icon:     "ti-bolt",
		Lead:     "A global trigger does a task for you on a schedule or when something happens, like a failed pipeline. You get the answer as a notification.",
		LinkURL:  "/triggers",
		LinkText: "Open global triggers",
		Items: []DocsItem{
			{
				Title: "Open and make one",
				Desc:  `<em>Triggers</em> <i class="ti ti-bolt align-text-bottom" aria-hidden="true"></i> in the rail opens the one you looked at last beside the list of them all. On a phone <em>Global triggers</em> in the Cockpit sheet opens the list. A dot on both marks unread news. While there is none, the page offers three examples: a summary every morning, a shutdown of the running Compose stacks every evening and a review of the week on Friday. A tap on one fills in the form, and nothing is saved before <em>Add global trigger</em>. For your own idea, tell an assistant what you need and when, and say “global”, otherwise it belongs to that assistant. New global trigger <i class="ti ti-plus align-text-bottom" aria-hidden="true"></i> makes one with the fields of an assistant's trigger, its coder and its model. Every assistant can change, pause and delete a global trigger. Guests of a shared link never see one.`,
			},
			{
				Title: "When it fires",
				Desc:  `A global trigger belongs to no assistant. It fires on the events an assistant's trigger takes, on the jobs of every assistant and on the compose runs of assistants and global triggers. Each run starts afresh in the trigger's own directory, whose files stay for the next run. It neither reads nor writes the assistants' memory. An answer lands on the trigger's page and is notified, unless it only says NOTHING. A <em>Condition</em> can decide whether the task starts, see Assistants.`,
			},
			{
				Title:    "Its files",
				Tag:      "Files",
				TagClass: "bg-blue-lt",
				Desc:     `The folder <i class="ti ti-folder align-text-bottom" aria-hidden="true"></i> in the trigger's head and <em>Files</em> in its row's menu open its workspace in the editor. <code>trigger-files</code> holds what it wrote and the files for its task. The folder is there before the first run, so you can put a file there. An assistant or another global trigger copies files there with <code>--file</code> when it makes or changes the trigger. On disk it is <code>assistant/triggers/&lt;id&gt;/workspace/trigger-files</code> in the state directory, by default <code>~/.local/state/dev-cockpit</code>. The id is in the address of the trigger's page. The editor works as in the workspace of an assistant, see Assistants. Tabs and layout are kept per trigger and device. The name and the arrow <i class="ti ti-arrow-left align-text-bottom" aria-hidden="true"></i> in the editor's head lead back to the trigger's page. An older trigger may also have files in <code>assistant-files</code>. A link in an answer to a file in one of these folders says so if the file was already gone when the answer loaded, and downloads it once it is back. A link with plain spaces or <code>%20</code> in its path does neither.`,
			},
			{
				Title: "What it runs on",
				Desc:  `The coder and the model are stored on the trigger, a later change of a default or of an assistant's models does not move it. The form starts on the coder of a new assistant and the model its triggers would run on. Another coder brings its own models. <em>Default (CLI)</em> stores that the CLI picks the model. An empty effort is the CLI's level. One an assistant makes takes that assistant's coder and the model its triggers run on at that moment, unless the command names others.`,
			},
			{
				Title: "The list and the page of a global trigger",
				Desc:  `A row shows the trigger's name and its event, without a name the event alone. A schedule shows its next run or No next run, and no event if it has a name. A row also shows the last result of the condition, a waiting approval and the start of the last answer. A badge beside the name says Paused, Done or Expired. A dot runs along the icon while the trigger or its condition runs. On a phone the arrow <i class="ti ti-arrow-left align-text-bottom" aria-hidden="true"></i> in a trigger's head opens the list again. The menu <i class="ti ti-dots align-text-bottom" aria-hidden="true"></i>, a right click or a long press offers Open, Files, Change, Pause or Resume, and Delete, on a done or expired one only Open, Files and Delete. The page of a trigger keeps the last 50 answers, each with what fired it, and the last 50 notes on approvals and compose runs, the newest on top. Long answers before the newest are folded. Pictures, clips and files from the trigger's directory open from the answer, also with spaces in their names. HTML and SVG files run no script. The chevron <i class="ti ti-chevron-down align-text-bottom" aria-hidden="true"></i> shows the task, the last fire and the condition with its last result. An open approval stands there as a card instead of the dialog. List and page update by themselves and keep your place once you scrolled down. <em>New answer</em> leads to an answer that came in above.`,
			},
			{
				Title: "Pause a global trigger",
				Desc:  `<em>Pause</em> <i class="ti ti-player-pause align-text-bottom" aria-hidden="true"></i> in the row's menu or in the head of its page pauses a global trigger, <em>Resume</em> <i class="ti ti-player-play align-text-bottom" aria-hidden="true"></i> in the same place resumes it. ` + docsPause,
			},
			{
				Title:    "Put the list in your own order",
				Tag:      "Sorting",
				TagClass: "bg-blue-lt",
				Desc:     `Drag a row where you want it, on a phone by its grip <i class="ti ti-grip-vertical align-text-bottom" aria-hidden="true"></i>. The order is kept on the server, so it comes back after a reload and on every other device. A new trigger goes to the top. A trigger keeps its place when it answers, when it is changed and when it is done or expired.`,
			},
			{
				Title: "What it can do",
				Desc:  `It starts, reads, prompts, renames and deletes assistants. It uses projects, worktrees, tags, compose commands, forges, line comments, global triggers and tabs of your browser as an assistant does. It reads every job. It starts, prompts, reads, stops, resumes and deletes coders, and it may change files of a project. A coder it starts is one of yours with no job, nobody watches it. It cannot steer a coder, it starts an assistant for that. It asks for the same approvals as an assistant.`,
			},
			{
				Title: "How long it stays",
				Desc:  `A global trigger stays until you delete it, also once it is done or expired or the assistant that made it is deleted. Deleting it deletes its answers and files, stops its run and declines its open approvals. A backup carries the triggers with their order, answers and files in the section Global triggers.`,
			},
		},
	}
}
