package render

func docsConceptsTopic() DocsTopic {
	return DocsTopic{
		Key:   "concepts",
		Title: "Concepts",
		Icon:  "ti-bulb",
		Lead:  "The parts of the cockpit and the order to use them in.",
		Intro: `Pick a project, start a coder in it, and hand larger tasks to an assistant. Projects shows these steps as <em>Getting started</em>, each with a button that takes you there, until there is both a coder and an assistant. A check marks the coder or assistant step once it is done. <em>Hide</em> removes them for good.`,
		Items: []DocsItem{
			{
				Title: "Project",
				Desc:  `A folder in the projects directory, mostly a git repository. The plus <i class="ti ti-plus align-text-bottom" aria-hidden="true"></i> over the project list creates one or clones a repository.`,
			},
			{
				Title: "Coder",
				Desc:  `An AI coding CLI, like Claude Code, Copilot or OpenCode, running in a project in its own terminal. <em>New coder</em> in a project's menu <i class="ti ti-dots align-text-bottom" aria-hidden="true"></i> starts one. With <em>Automatic approval</em> it edits files and runs commands without asking you.`,
			},
			{
				Title: "Worktree",
				Desc:  `A second folder of the same repository with a branch of its own. Two coders can work on two branches at once. <em>New worktree</em> in a project's Git menu makes one.`,
			},
			{
				Title: "Shell",
				Desc:  `A plain terminal in a project. <em>New shell</em> in a project's menu <i class="ti ti-dots align-text-bottom" aria-hidden="true"></i> starts one.`,
			},
			{
				Title: "Assistant",
				Desc:  `A conversation that takes a task, starts coders for it, steers them and reports when they are done or stuck. Several run side by side, each with its own thread. The button on the empty Assistants page starts the first.`,
			},
			{
				Title: "Job",
				Desc:  `A task an assistant hands to a coder it steers. It stays open until the coder is done, blocked or the job expires. Jobs stand under <em>Coders</em> in the assistant's <em>Watching</em>.`,
			},
			{
				Title: "Trigger",
				Desc:  `An event that wakes an assistant: a job closing, a cron schedule, a pipeline on a forge, and more. A <a href="/triggers">global trigger</a> belongs to no assistant and runs a task of its own.`,
			},
			{
				Title: "Approval",
				Desc:  `A question before an assistant or a global trigger does something listed under <a href="/settings/approvals">Settings &rsaquo; Approvals</a>, like deleting a project. It waits until you answer.`,
			},
			{
				Title: "Forge",
				Desc:  `The site a repository lives on, GitHub or GitLab. With a token under <a href="/settings/forges">Settings &rsaquo; Forges</a> a project shows its pull or merge request and its pipeline.`,
			},
		},
	}
}
