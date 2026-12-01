package render

import (
	"fmt"
	"html/template"
	"strings"
)

func docsLoadingTopic() DocsTopic {
	return DocsTopic{
		Key:   "loading",
		Title: "How a page loads",
		Icon:  "ti-route",
		Lead:  "What a page waits for, what fills in after it, and what keeps it current.",
		Items: []DocsItem{
			{
				Title: "Priority content first",
				Desc:  `A page answers with what it is for and nothing slower: an assistant's page with its messages, the composer and the cards of its projects without git. A link or a row swaps the page as soon as that answer is there. Everything else is a secondary region: it stands on the page as a placeholder with the address of its content and fills in by itself.`,
			},
			{
				Title: "Secondary regions",
				Desc:  `Once the page stands, every secondary region on it asks for its content at the same time, so none waits for another. On an assistant's page these are the Projects tab, whose cards read <em>reading git…</em> until their git arrives, the Coders tab, which shows its count at once and its rows a moment later, and the switcher that a double tap on <kbd>Ctrl</kbd> opens. A region asks again only when the server says that something it shows moved: Projects on a move in git, the terminals, the projects, the forge, the line comments or the assistant, Coders on the assistant and the terminals, the switcher when it opens after a terminal, an assistant or a project moved. The aside puts back the tab, the unfolded rows and the scroll you left once its regions are filled.`,
			},
			{
				Title: "Git of the project cards",
				Desc:  `The cockpit keeps the last git read of every working copy the Projects tab showed: the branch, the uncommitted files and what the branch brought since the main branch. It keeps it under the working copy's fingerprint: its status, the commit of HEAD and the commit of the main branch. While a tab shows the cards, the git poller reads that fingerprint at the interval of <em>Look for changes every</em> in the editor's Git settings, and a card answers from the kept read without running git as long as the fingerprint holds, for every tab and every device. When the fingerprint moves, the poller signals once, every open tab asks, and git runs once for all of them. A change made outside the cockpit, by a coder or in a shell, shows with the poller's next round, as it does on a page that stands open. A commit, a checkout or a pull from the cockpit reads again at once. Without the poller a card runs the status alone and reads the rest only when the fingerprint moved. Lines changed again in a file that is already changed leave the status as it was, so their counts follow with the next move of the status.`,
			},
			{
				Title: "Before",
				Desc:  `Before, the page waited for git: one request built the thread, the whole aside with the git of every card, the Coders tab and the switcher, and the page swapped only when the slowest working copy had answered. Every move in git sent each open tab after the same read again.` + docsLoadingBefore(),
			},
			{
				Title: "Now",
				Desc:  `The page answers without git. Once it stands its regions ask side by side, the git read answers from the cache while the fingerprint holds, and the poller's signal costs one read per working copy.` + docsLoadingAfter(),
			},
		},
	}
}

// docsLane is one actor of a diagram, a column with its name on top and its
// line down the page.
type docsLane struct {
	name string
	x    int
}

// docsStep is one message between two lanes at height y, or a note beside a
// lane where from and to are the same.
type docsStep struct {
	from, to int
	y        int
	text     string
	strong   bool
	dashed   bool
}

// docsDiagram draws a sequence of messages between lanes as inline SVG in the
// page's own colors, so it needs no script and follows the theme.
func docsDiagram(id, label string, height int, lanes []docsLane, steps []docsStep) template.HTML {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="d-block w-100 my-3" viewBox="0 0 640 %d" role="img" aria-label="%s" style="max-width:640px;font-size:11px">`, height, template.HTMLEscapeString(label))
	fmt.Fprintf(&b, `<title>%s</title>`, template.HTMLEscapeString(label))
	b.WriteString(`<defs>`)
	for _, marker := range []string{"secondary", "primary"} {
		fmt.Fprintf(&b, `<marker id="%s-%s" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L10 5L0 10z" style="fill:var(--tblr-%s)"/></marker>`, id, marker, marker)
	}
	b.WriteString(`</defs>`)
	for _, lane := range lanes {
		fmt.Fprintf(&b, `<rect x="%d" y="4" width="120" height="22" rx="4" style="fill:var(--tblr-bg-surface-secondary);stroke:var(--tblr-border-color)"/>`, lane.x-60)
		fmt.Fprintf(&b, `<text x="%d" y="19" text-anchor="middle" style="fill:var(--tblr-body-color);font-weight:600">%s</text>`, lane.x, template.HTMLEscapeString(lane.name))
		fmt.Fprintf(&b, `<line x1="%d" y1="26" x2="%d" y2="%d" style="stroke:var(--tblr-border-color);stroke-dasharray:3 3"/>`, lane.x, lane.x, height-4)
	}
	for _, step := range steps {
		tone := "secondary"
		if step.strong {
			tone = "primary"
		}
		color := "var(--tblr-" + tone + ")"
		from, to := lanes[step.from].x, lanes[step.to].x
		if from == to {
			x, anchor := from+8, "start"
			if step.from == len(lanes)-1 {
				x, anchor = from-8, "end"
			}
			fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="%s" style="fill:%s">%s</text>`, x, step.y+4, anchor, color, template.HTMLEscapeString(step.text))
			continue
		}
		dash := ""
		if step.dashed {
			dash = ";stroke-dasharray:5 3"
		}
		fmt.Fprintf(&b, `<line x1="%d" y1="%d" x2="%d" y2="%d" marker-end="url(#%s-%s)" style="stroke:%s;stroke-width:1.5%s"/>`, from, step.y, to, step.y, id, tone, color, dash)
		fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" style="fill:var(--tblr-body-color)">%s</text>`, (from+to)/2, step.y-5, template.HTMLEscapeString(step.text))
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

func docsLoadingBefore() template.HTML {
	browser, server, git := 0, 1, 2
	return docsDiagram("dc-docs-before", "Before: one request waits for git", 230, []docsLane{{"Browser", 80}, {"Server", 330}, {"git", 570}}, []docsStep{
		{from: browser, to: server, y: 52, text: "GET /assistants/<id>", strong: true},
		{from: server, to: server, y: 70, text: "thread, composer, Coders, switcher"},
		{from: server, to: git, y: 96, text: "status, then the pair: diff, ls-files, rev-list"},
		{from: git, to: server, y: 122, text: "0.4 to 1.8 s for a large working copy", dashed: true},
		{from: server, to: browser, y: 150, text: "one page, the aside with git inside", strong: true, dashed: true},
		{from: browser, to: browser, y: 172, text: "the page swaps only now"},
		{from: browser, to: server, y: 202, text: "each tab, on every git signal: the same read"},
		{from: server, to: git, y: 202, text: "again"},
	})
}

func docsLoadingAfter() template.HTML {
	browser, server, cache, poller := 0, 1, 2, 3
	return docsDiagram("dc-docs-now", "Now: priority content, then the secondary regions side by side, git from the cache", 350, []docsLane{{"Browser", 70}, {"Server", 250}, {"git cache", 420}, {"Poller", 570}}, []docsStep{
		{from: browser, to: server, y: 52, text: "GET /assistants/<id>", strong: true},
		{from: server, to: browser, y: 78, text: "thread, composer, cards without git", strong: true, dashed: true},
		{from: browser, to: browser, y: 98, text: "the page swaps, then its regions ask at once:"},
		{from: browser, to: server, y: 122, text: "GET /assistants/projects"},
		{from: browser, to: server, y: 142, text: "GET /assistants/jobs"},
		{from: browser, to: server, y: 162, text: "GET /terminal-tabs"},
		{from: server, to: cache, y: 122, text: "read the cards"},
		{from: cache, to: server, y: 146, text: "fingerprint held: no git", dashed: true},
		{from: server, to: browser, y: 188, text: "three fragments, each into its region", dashed: true},
		{from: poller, to: poller, y: 214, text: "every few seconds:"},
		{from: poller, to: poller, y: 230, text: "status, HEAD, main"},
		{from: poller, to: cache, y: 252, text: "fingerprint"},
		{from: poller, to: browser, y: 278, text: "moved: the git signal over /events, once per round", strong: true},
		{from: browser, to: server, y: 304, text: "every tab asks"},
		{from: server, to: cache, y: 304, text: "one read per round"},
		{from: cache, to: cache, y: 326, text: "the other requests wait and share it"},
	})
}
