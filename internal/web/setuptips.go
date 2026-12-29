package web

import (
	"fmt"
	"html/template"

	"github.com/marein/dev-cockpit/internal/coder/claude/statusline"
	"github.com/marein/dev-cockpit/internal/git"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/marein/dev-cockpit/internal/setup"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// setupTip is one tip of the Setup page. Nothing checks whether it was followed.
type setupTip struct {
	setup.Tip
	view render.SetupTip
}

// setupTips is the one list of tips. A change of a control a tip names changes
// the tip, setup-tips-use.js follows each but the install tip.
func (s *Server) setupTips() []setupTip {
	always := func() bool { return true }
	assistants := func() bool { return len(s.assistants.Coders()) > 0 }
	claude := s.coderByID(statusline.CoderID)
	statusLineURL := ""
	if claude != nil {
		statusLineURL = s.coderBase(claude) + "/" + statusLineSection + "#settings-statusline"
	}
	tip := func(id string, offered func() bool, view render.SetupTip) setupTip {
		view.ID = id
		return setupTip{setup.Tip{ID: id, Offered: offered}, view}
	}
	return []setupTip{
		tip("install", always, render.SetupTip{
			Icon:  "ti-app-window",
			Title: "Install the cockpit as an app",
			Text:  `The installed app has its own icon and window. Push notifications on iPhone and iPad and shortcuts like <span class="text-nowrap"><kbd>Ctrl</kbd>+<kbd>Tab</kbd></span> on a computer work only in the installed app.`,
			Ways: []render.SetupTipWay{
				{Name: "iPhone and iPad", Text: `In Safari, tap <em>Share</em>, then <em>Add to Home Screen</em>. If you see no <em>Share</em>, tap the three dots first.`},
				{Name: "Android", Text: `In Chrome, tap the three dots, then <em>Add to Home screen</em>, then <em>Install</em>.`},
				{Name: "Desktop", Text: `In Chrome or Edge, click the install icon in the address bar. In Safari, choose <em>File</em>, then <em>Add to Dock</em>.`},
			},
		}),
		tip("share", always, render.SetupTip{
			Icon:     "ti-share",
			Title:    "Share a project or an assistant",
			Text:     `A link opens it without a login, read only unless you allow more. The link expires after the time you set.`,
			Link:     settingsSharingNewPath,
			LinkText: "New link",
		}),
		tip("switcher", always, render.SetupTip{
			Icon:  "ti-keyboard",
			Title: "Switch pages with Ctrl twice",
			Tag:   "Keyboard",
			Text:  `Tap <kbd>Ctrl</kbd> twice, or <kbd>Cmd</kbd> on a Mac, and type part of the name of a terminal, an assistant or a project. <kbd>Enter</kbd> opens the marked row.`,
		}),
		tip("file-links", always, render.SetupTip{
			Icon:  "ti-file-code",
			Title: "Open files from a terminal",
			Text:  `Click or tap a file's path in a terminal to open it in the editor. A line number after it, like <code>main.go:42</code>, places the cursor.`,
		}),
		tip("mention", assistants, render.SetupTip{
			Icon:     "ti-at",
			Title:    "Point an assistant at a file",
			Text:     `Type <kbd>@</kbd> in the message box and pick a project, then a file or a folder. Its full path goes into the message.`,
			Link:     "/assistants",
			LinkText: "Open assistants",
		}),
		tip("skill", assistants, render.SetupTip{
			Icon:     "ti-slash",
			Title:    "Start a skill with a slash",
			Text:     `Type <kbd>/</kbd> at the start of the message box and pick a skill of the assistant's coder.`,
			Link:     "/assistants",
			LinkText: "Open assistants",
		}),
		tip("quote", assistants, render.SetupTip{
			Icon:     "ti-quote",
			Title:    "Quote a passage to an assistant",
			Text:     `In an assistant, select text in a message or in a Markdown file under <em>Files</em>. Press <kbd>Q</kbd> or choose <em>Quote</em>, and the passage goes along with your next message.`,
			Link:     "/assistants",
			LinkText: "Open assistants",
		}),
		tip("trigger", assistants, render.SetupTip{
			Icon:     "ti-bolt",
			Title:    "Let a task run by itself",
			Text:     `A global trigger runs a task on a schedule or on an event, like a failed pipeline. You get the answer as a notification.`,
			Link:     GlobalTriggersPath,
			LinkText: "Open global triggers",
		}),
		tip("line-comments", assistants, render.SetupTip{
			Icon:     "ti-message-2",
			Title:    "Review code line by line",
			Text:     `Click a line number in the editor to write a comment. Then ask an assistant to work through the project's line comments.`,
			Link:     "/editor",
			LinkText: "Open the editor",
		}),
		tip("split", always, render.SetupTip{
			Icon:  "ti-layout-columns",
			Title: "Put terminals side by side",
			Tag:   "Desktop",
			Text:  `Drag a terminal's tab onto the middle of another tab, hold it there briefly and drop it. Both then share one view.`,
		}),
		tip("swipe", always, render.SetupTip{
			Icon:  "ti-hand-move",
			Title: "Swipe to the next terminal",
			Tag:   "Touch",
			Text:  `Swipe sideways across the middle of a terminal. Swiping up or down scrolls its history.`,
		}),
		tip("worktree-script", git.Available, render.SetupTip{
			Icon:     "ti-git-fork",
			Title:    "Prepare every new worktree",
			Text:     template.HTML(fmt.Sprintf(`Name files git ignores, like <code>.env</code>, in the project's <code>.worktreeinclude</code>. Every new worktree gets a copy of them. Then your script runs in it, for at most %.0f seconds.`, project.PostScriptTimeout.Seconds())),
			Link:     "/settings/projects/worktrees#settings-projects-worktrees",
			LinkText: "Open the script",
		}),
		tip("status-line", func() bool { return s.coderByID(statusline.CoderID) != nil }, render.SetupTip{
			Icon:     "ti-gauge",
			Title:    "Set up claude's status line",
			Text:     `Choose what the line under claude's prompt shows, like the context used, the cost and your limits.`,
			Link:     statusLineURL,
			LinkText: "Open the status line",
		}),
	}
}
