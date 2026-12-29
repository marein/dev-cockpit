package render

func docsConceptsTopic() DocsTopic {
	return DocsTopic{
		Key:   "concepts",
		Title: "Concepts",
		Icon:  "ti-bulb",
		Lead:  "The parts of the cockpit and the order to use them in.",
		Intro: `Create or clone a project, then start an assistant and tell it what you want done. It starts coders for the work and steers them. You can also work directly and start a coder or a shell yourself. Projects shows these steps as <em>Getting started</em> until there is an assistant. <em>Hide</em> removes them for good.`,
		Items: []DocsItem{
			{
				Title: "Project",
				Desc:  `A folder in the projects directory, mostly a git repository. The plus <i class="ti ti-plus align-text-bottom" aria-hidden="true"></i> over the project list creates one or clones a repository.`,
			},
			{
				Title: "Assistant",
				Desc:  `A conversation you give a task in your own words. It reads your projects, starts coders, steers them and reports when they are done or stuck. It can also create projects and set triggers. Several run side by side, each with its own thread. The button on the empty Assistants page starts the first.`,
			},
			{
				Title: "Coder",
				Desc:  `An AI coding CLI, like Claude Code, Copilot or OpenCode, running in a project in its own terminal. An assistant starts and steers coders for you. To work with one yourself, <em>New coder</em> in a project's menu <i class="ti ti-dots align-text-bottom" aria-hidden="true"></i> starts it. With <em>Automatic approval</em> it edits files and runs commands without asking you.`,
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
				Title: "Shell",
				Desc:  `A plain terminal in a project, for commands you type yourself. An assistant can read it. <em>New shell</em> in a project's menu <i class="ti ti-dots align-text-bottom" aria-hidden="true"></i> starts one.`,
			},
			{
				Title: "Worktree",
				Desc:  `A second folder of the same repository with a branch of its own. Two coders can work on two branches at once. <em>New worktree</em> in a project's Git menu makes one.`,
			},
			{
				Title: "Forge",
				Desc:  `The site a repository lives on, GitHub or GitLab. With a token under <a href="/settings/forges">Settings &rsaquo; Forges</a> a project shows its pull or merge request and its pipeline.`,
			},
		},
	}
}
