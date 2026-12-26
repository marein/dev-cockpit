package web

import (
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/marein/dev-cockpit/internal/setup"
	"github.com/marein/dev-cockpit/internal/slack"
	"github.com/marein/dev-cockpit/internal/telegram"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const setupPath = "/setup"

const setupLocalRefusal = "Only the user opens and changes Setup, in the browser. Ask the user."

const (
	setupMessengers = "messengers"
	setupPush       = "push"
	setupExtension  = "browser-extension"
	setupForge      = "forge"
)

// setupEntry is one item: how it is checked and what the page says about it.
// The fragment of its URL is the id of the place its settings page marks. pages
// are further settings pages of the item, with a place of the same id. picture
// fills in the example its picture shows.
type setupEntry struct {
	setup.Item
	view    render.SetupItem
	pages   []string
	picture func(*render.SetupItem)
}

// covers says whether path is one of the item's settings pages or below one.
func (e setupEntry) covers(path string) bool {
	own, _, _ := strings.Cut(e.view.URL, "#")
	return slices.ContainsFunc(append([]string{own}, e.pages...), func(page string) bool {
		return path == page || strings.HasPrefix(path, page+"/")
	})
}

// link leads to the item's settings, its query has the item's place marked there.
func (e setupEntry) link() render.SetupLink {
	page, spot, _ := strings.Cut(e.view.URL, "#")
	return render.SetupLink{ID: e.ID, Name: e.view.Name, Icon: e.view.Icon, URL: page + "?setup=" + e.ID + "#" + spot}
}

type setupList []setupEntry

func (l setupList) find(id string) *setupEntry {
	i := slices.IndexFunc(l, func(e setupEntry) bool { return e.ID == id })
	if i < 0 {
		return nil
	}
	return &l[i]
}

// setupEntries is the one list of items. A new item needs an entry here, its
// picture in setup.gohtml and a Check with its id where it starts to work.
func (s *Server) setupEntries() setupList {
	always := func() bool { return true }
	messengers := slackSettingsPath
	if s.slack == nil {
		messengers = telegramSettingsPath
	}
	return setupList{
		{
			Item: setup.Item{ID: setupMessengers, Offered: func() bool { return len(s.setupBots()) > 0 }, Works: s.messengerWorks},
			view: render.SetupItem{
				Name:  "Messengers",
				Icon:  "ti-message-chatbot",
				Title: "Talk to your assistants from " + strings.Join(s.setupBots(), " or "),
				Text:  "Your own bot passes your messages on and posts answers, questions and approval requests.",
				URL:   messengers + "#settings-messengers",
			},
			pages:   []string{slackSettingsPath, telegramSettingsPath},
			picture: func(item *render.SetupItem) { item.Messages = render.SetupChat(s.setupSource()) },
		},
		{
			Item: setup.Item{ID: setupPush, Offered: always, Works: func() bool { return s.pusher.WebPush.LiveCount() > 0 }},
			view: render.SetupItem{
				Name:  "Push notifications",
				Icon:  "ti-bell",
				Title: "Get notifications with the cockpit closed",
				Text:  "Phones and computers you enable show the cockpit's news as system notifications.",
				URL:   "/settings/notifications#settings-webpush",
			},
		},
		{
			Item: setup.Item{ID: setupExtension, Offered: always, Works: func() bool { return len(s.browserExtensionTokens.List()) > 0 }},
			view: render.SetupItem{
				Name:  "Browser extension",
				Icon:  "ti-puzzle",
				Title: "Show an assistant what you see on a page",
				Text:  "Pick elements, draw on the page or add console errors, then send it all with a note.",
				URL:   settingsBrowserPath + "#settings-browser-extension",
			},
			picture: func(item *render.SetupItem) { item.Messages = render.SetupPicked() },
		},
		{
			Item: setup.Item{ID: setupForge, Offered: func() bool { return s.forge != nil }, Works: func() bool { return s.forge.Accepted() }},
			view: render.SetupItem{
				Name:  "Forge token",
				Icon:  "ti-git-pull-request",
				Title: "See pull requests and pipelines on your projects",
				Text:  "With a GitHub or GitLab token you see the pull request and the pipeline of the checked out branch, and a failed pipeline sends a notification.",
				URL:   settingsForgesPath + "#settings-forge-hosts",
			},
			picture: func(item *render.SetupItem) { item.Projects = render.SetupForge(s.forge.Kinds()) },
		},
	}
}

func (s *Server) newSetup() *setup.Service {
	var items []setup.Item
	for _, entry := range s.setupEntries() {
		items = append(items, entry.Item)
	}
	var tips []setup.Tip
	for _, tip := range s.setupTips() {
		tips = append(tips, tip.Tip)
	}
	return setup.New(s.settings, items, tips, func(ended bool) {
		if ended {
			s.notifier.MarkTargetRead(notify.SetupTarget)
		}
		s.bus.Publish(s.setupEvent())
	})
}

// setupStatus is what every page of the owner shows of the setup. It is read
// from memory.
func (s *Server) setupStatus(c *gin.Context) render.SetupStatus {
	var status render.SetupStatus
	if s.localCall(c) {
		return status
	}
	entries := s.setupEntries()
	for _, state := range s.setup.States() {
		switch {
		case state.Done:
			status.Done++
		case state.Open():
			status.Open = append(status.Open, entries.find(state.ID).link())
		}
	}
	return status
}

// setupWay is the line of the item this settings page belongs to, nil on every
// other page.
func (s *Server) setupWay(c *gin.Context) *render.SetupWay {
	entries := s.setupEntries()
	at := slices.IndexFunc(entries, func(e setupEntry) bool { return e.covers(c.Request.URL.Path) })
	if at < 0 || s.localCall(c) {
		return nil
	}
	return s.setupWayOf(entries[at].ID)
}

// setupWayOf answers the line of one item, nil for one that is not offered.
// Next is the first open item after it in the list, which starts over at its
// end.
func (s *Server) setupWayOf(id string) *render.SetupWay {
	states := s.setup.States()
	at := slices.IndexFunc(states, func(state setup.State) bool { return state.ID == id })
	if at < 0 {
		return nil
	}
	entries := s.setupEntries()
	way := &render.SetupWay{SetupLink: entries.find(id).link()}
	if !states[at].Done {
		if states[at].Open() {
			way.State = "open"
		}
		return way
	}
	for _, state := range slices.Concat(states[at+1:], states[:at]) {
		if state.Open() {
			next := entries.find(state.ID).link()
			way.State, way.Next = "done", &next
			return way
		}
	}
	return way
}

// CheckSetup checks every item once the services run. Later each item is
// checked on the events of its own service.
func (s *Server) CheckSetup() { s.setup.Check() }

// MeetSetup records the items this version added and hands the names of the
// open ones to ring, with one key per set of items. Later ring gets no names
// and no key each time the last open item gets done.
func (s *Server) MeetSetup(ring func(names []string, key string)) {
	s.setup.Meet(func(ids []string) {
		var names []string
		entries := s.setupEntries()
		for _, id := range ids {
			names = append(names, entries.find(id).view.Name)
		}
		key := ""
		if len(ids) > 0 {
			key = "setup:" + strings.Join(ids, ",")
		}
		ring(names, key)
	})
}

func (s *Server) setupEvent() eventbus.Event {
	open := 0
	for _, state := range s.setup.States() {
		if state.Open() {
			open++
		}
	}
	return eventbus.Event{Type: "setup", Data: map[string]int{"open": open}}
}

// setupBots names the chat bots this distribution carries.
func (s *Server) setupBots() []string {
	var names []string
	if s.slack != nil {
		names = append(names, assistant.SourceOf(assistant.FromSlack).Label)
	}
	if s.telegram != nil {
		names = append(names, assistant.SourceOf(assistant.FromTelegram).Label)
	}
	return names
}

func (s *Server) setupSource() assistant.MessageSource {
	if s.slack == nil {
		return assistant.SourceOf(assistant.FromTelegram)
	}
	return assistant.SourceOf(assistant.FromSlack)
}

func (s *Server) messengerWorks() bool {
	if s.slack != nil {
		if st := s.slack.Status(); st.State == slack.StateConnected && st.Owner != "" {
			return true
		}
	}
	if s.telegram != nil {
		if st := s.telegram.Status(); st.State == telegram.StateConnected && st.Owner != "" {
			return true
		}
	}
	return false
}

func (s *Server) refuseLocalSetup(c *gin.Context) bool {
	if !s.localCall(c) {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{"error": setupLocalRefusal})
	return true
}

func (s *Server) handleSetup(c *gin.Context) {
	if s.refuseLocalSetup(c) {
		return
	}
	s.notifier.MarkTargetRead(notify.SetupTarget)
	s.renderSetup(c, http.StatusOK, "")
}

func (s *Server) renderSetup(c *gin.Context, code int, refusal string) {
	data := s.setupData(s.page(c, "Setup", "settings"))
	data.SettingsNav = s.settingsNav("setup")
	if refusal != "" {
		data.Page.Flash = render.Flash{Message: refusal, Level: "error"}
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(code, "setup.gohtml", data)
}

// handleSetupItems is the list alone, pulled again on every setup event.
func (s *Server) handleSetupItems(c *gin.Context) {
	s.setupFragment(c, "setup_items", func(page render.Page) any { return s.setupData(page) })
}

// handleSetupRing is the ring with its menu, pulled again on every setup event.
func (s *Server) handleSetupRing(c *gin.Context) {
	s.setupFragment(c, "setup_ring.gohtml", func(page render.Page) any { return page })
}

// handleSetupWay is the line of one item, pulled again on every setup event.
func (s *Server) handleSetupWay(c *gin.Context) {
	s.setupFragment(c, "setup_way.gohtml", func(page render.Page) any {
		page.SetupWay = s.setupWayOf(c.Param("id"))
		return page
	})
}

func (s *Server) setupFragment(c *gin.Context, name string, data func(render.Page) any) {
	if s.refuseLocalSetup(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(http.StatusOK, name, data(render.Page{CSRFToken: s.csrfToken(c), Setup: s.setupStatus(c)}))
}

func (s *Server) setupData(page render.Page) render.SetupData {
	data := render.SetupData{Page: page}
	entries := s.setupEntries()
	for _, state := range s.setup.States() {
		entry := entries.find(state.ID)
		item := entry.view
		item.URL = entry.link().URL
		item.ID, item.Done, item.Hidden = state.ID, state.Done, state.Hidden
		if entry.picture != nil {
			entry.picture(&item)
		}
		data.Items = append(data.Items, item)
	}
	read := map[string]bool{}
	for _, state := range s.setup.Tips() {
		read[state.ID] = state.Read
	}
	for _, tip := range s.setupTips() {
		if was, offered := read[tip.ID]; offered {
			tip.view.Read = was
			data.Tips = append(data.Tips, tip.view)
		}
	}
	return data
}

// handleSetupSave is the setup's one POST. Its form hides an item, shows a
// hidden one again or marks a tip as read. Scripts get JSON and pull their part
// themselves.
func (s *Server) handleSetupSave(c *gin.Context) {
	if s.refuseLocalSetup(c) {
		return
	}
	refusal := ""
	switch c.PostForm("form") {
	case "hide":
		if err := s.setup.Hide(c.PostForm("id")); err != nil {
			refusal = err.Error()
		}
	case "show":
		if err := s.setup.Unhide(c.PostForm("id")); err != nil {
			refusal = err.Error()
		}
	case "read":
		if err := s.setup.ReadTip(c.PostForm("id")); err != nil {
			refusal = err.Error()
		}
	default:
		refusal = "Unknown form."
	}
	switch {
	case refusal != "" && wantsJSON(c.Request):
		c.JSON(http.StatusBadRequest, gin.H{"error": refusal})
	case refusal != "":
		s.renderSetup(c, http.StatusBadRequest, refusal)
	case wantsJSON(c.Request):
		c.JSON(http.StatusOK, gin.H{})
	default:
		c.Redirect(http.StatusSeeOther, setupPath)
	}
}
