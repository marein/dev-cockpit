package web

import (
	"hash/fnv"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/web/render"
	"golang.org/x/net/html"
)

// An assistant on a link is a guest face of the owner's assistant page: its
// conversation, live, from its last messages back a batch at a time like the
// owner's, its jobs, its triggers and the files of its workspace beside it,
// and the running coders of its jobs among the link's terminals. A guest never
// gets assistant.GeneratedFiles, the owner's memory is in them. Nothing of the
// owner's composer, memory, approvals, drafts, unsent files or speech reaches a
// guest, and no job or trigger is made, changed or ended from there. Under
// share.Write a guest writes what shareassistantsend.go takes, the picks and the
// compaction of the context ring among it, and changes files in the Files tab,
// any other guest changes nothing and reads neither the ring nor the picks.

func guestAssistantURL(g *guest, id string) string {
	return g.base + "/assistants/" + id
}

// guestAssistant binds an assistant route to an assistant of the link that
// stands, named in the path or, on the lists of jobs and triggers and the
// mentions of its message box, in the `assistant` query. Any other answers
// like an address that does not exist.
func (s *Server) guestAssistant(c *gin.Context) {
	g, ok := guestOf(c)
	if !ok {
		s.handleNotFound(c)
		return
	}
	id := c.Param("id")
	if id == "" {
		id = strings.TrimSpace(c.Query("assistant"))
	}
	inst, ok := s.liveShareAssistant(g.share, id)
	if !ok {
		s.handleNotFound(c)
		return
	}
	g.bindAssistant(inst)
	c.Next()
}

// shareCoders answers the coders assistants of a link open, by id, each with
// the assistant it is shown through: every running coder one of them steers
// or once steered, unless another assistant steers it now. A coder that
// stopped is none of them, a guest sees only what runs.
func (s *Server) shareCoders(assistants []string) map[string]string {
	out := map[string]string{}
	for _, id := range assistants {
		for _, terminal := range s.runningJobCoders(id) {
			if _, seen := out[terminal]; seen {
				continue
			}
			if now, ok := s.watcher.Get(terminal); ok && now.State.Open() && now.Owner != id {
				continue
			}
			out[terminal] = id
		}
	}
	return out
}

// shareHelpers are the ids of a link's assistants that are not gone, read
// without their transcripts, which a guest's terminal list and every bare
// request of a guest ask for. One gone for certain leaves every link, the way
// liveShareAssistant takes it off.
func (s *Server) shareHelpers(sh share.Share) []string {
	var out []string
	for _, id := range sh.Targets(share.KindAssistant) {
		if s.assistants.Gone(id) {
			s.unshareAssistant(id)
			continue
		}
		out = append(out, id)
	}
	return out
}

// handleShareAssistantsEntry answers a guest's Assistants entry with the
// conversation of the link's first assistant, a See Other nobody may cache.
func (s *Server) handleShareAssistantsEntry(c *gin.Context) {
	g, _ := guestOf(c)
	ids := s.shareHelpers(g.share)
	if len(ids) == 0 {
		s.handleNotFound(c)
		return
	}
	c.Redirect(http.StatusSeeOther, guestAssistantURL(g, ids[0]))
}

// handleShareAssistant renders an assistant's conversation for a guest the
// way the owner's page renders it, its window or from the message from names
// on, with its jobs and triggers beside it. The page pulls itself again from
// its window whenever its stream says the thread moved, the two lists pull
// themselves on the assistant signal.
func (s *Server) handleShareAssistant(c *gin.Context) {
	s.renderShareAssistant(c, http.StatusOK, render.GuestComposer{})
}

func (s *Server) renderShareAssistant(c *gin.Context, status int, composer render.GuestComposer) {
	g, _ := guestOf(c)
	inst := g.assistant
	name := strings.TrimSpace(inst.Title)
	title := assistant.Name
	if name != "" {
		title = name + " - " + assistant.Name
	}
	base := guestAssistantURL(g, inst.ID)
	start, end, pullFrom := assistantWindow(inst.Messages, c.Query("from"))
	jobs, older := s.guestJobViews(g, inst.ID, false)
	data := render.GuestAssistantData{
		Page:            s.page(c, title, "assistants"),
		ID:              inst.ID,
		Name:            name,
		StreamURL:       base + "/stream",
		PageURL:         base,
		Messages:        s.guestChatViews(g, inst, start, end),
		Earlier:         assistantEarlier(inst.Messages, base, start),
		Later:           assistantLater(inst.Messages, base, end),
		PullFrom:        pullFrom,
		Ctx:             s.guestAssistantsCtx(g, "/assistants/"+inst.ID),
		Running:         activity.Mark(s.assistants.RunningSince(inst.ID)),
		Jobs:            jobs,
		JobsOpen:        openJobs(jobs),
		JobsOlder:       older,
		JobsListURL:     g.base + assistantJobsPath + "?assistant=" + url.QueryEscape(inst.ID),
		Triggers:        s.guestTriggersData(g, inst.ID, false),
		TriggersListURL: g.base + assistantTriggersPath + "?assistant=" + url.QueryEscape(inst.ID),
	}
	data.ProjectsListURL, data.ProjectsWatchURL, data.ProjectViewURL, data.ProjectDiffURL = assistantProjectsURLs(g.base, inst.ID)
	data.FilesURL = base + "/files"
	data.PinsListURL = base + "/pins"
	data.Pins = s.guestPins(g)
	if c.GetHeader(pullHeader) == "" {
		data.Projects = s.guestProjectsData(g, s.assistantProjectsPending(inst.ID))
	}
	data.WatchingOpen = data.JobsOpen + data.Triggers.Open
	if g.access.Can(share.Write) {
		composer.As, composer.MaxBytes = g.share.Name, assistant.MaxPromptBytes
		composer.UploadURL, composer.MaxUploadBytes = base+"/user-upload", s.maxUploadBytes()
		composer.SkillsURL, composer.MentionQuery = base+"/skills", "?assistant="+url.QueryEscape(inst.ID)
		composer.PasteFileChars = assistantPaste.chars(s.settings)
		composer.Blocked = s.assistantBlockedReason(inst) != ""
		composer.Stop = s.assistants.StoppableBy(g.share.ID, inst.ID)
		composer.Context = s.guestContext(inst)
		data.Composer = &composer
	}
	c.HTML(status, "guest_assistant.gohtml", data)
}

// handleShareAssistantEarlier is the owner's batch of messages for a guest,
// of the assistant the link binds the request to, rendered the way the
// guest's page renders its window. A message the thread does not hold answers
// like an address that does not exist.
func (s *Server) handleShareAssistantEarlier(c *gin.Context) {
	g, _ := guestOf(c)
	inst := g.assistant
	start, end, err := batchSpan(inst.Messages, c.Request.URL.Query())
	if err != nil {
		s.handleNotFound(c)
		return
	}
	c.HTML(http.StatusOK, "assistant_earlier_batch.gohtml", batchData(inst.Messages, guestAssistantURL(g, inst.ID), start, end, s.guestChatViews(g, inst, start, end)))
}

// handleShareAssistantMessage is the owner's fragment of one message for a
// guest, which a question block of their page swaps itself for.
func (s *Server) handleShareAssistantMessage(c *gin.Context) {
	g, _ := guestOf(c)
	at := messageIndex(g.assistant.Messages, c.Param("messageId"))
	if at < 0 {
		s.handleNotFound(c)
		return
	}
	c.HTML(http.StatusOK, "assistant_message.gohtml", render.AssistantMessageData{Message: s.guestChatViews(g, g.assistant, at, at+1)[0]})
}

// handleShareAssistantJobs is the list of an assistant's jobs a guest's page
// pulls, the owner's fragment read only.
func (s *Server) handleShareAssistantJobs(c *gin.Context) {
	g, _ := guestOf(c)
	jobs, older := s.guestJobViews(g, g.assistant.ID, listsAll(c))
	c.HTML(http.StatusOK, "assistant_jobs_list.gohtml", render.AssistantData{
		Page:      render.Page{Access: g.access},
		Jobs:      jobs,
		JobsOpen:  openJobs(jobs),
		JobsOlder: older,
	})
}

// handleShareAssistantTriggers is the list of an assistant's triggers a
// guest's page pulls, the owner's fragment read only. The forms the owner's
// path also answers are never a guest's.
func (s *Server) handleShareAssistantTriggers(c *gin.Context) {
	g, _ := guestOf(c)
	c.HTML(http.StatusOK, "assistant_triggers_list.gohtml", s.guestTriggersData(g, g.assistant.ID, listsAll(c)))
}

// guestJobViews are an assistant's jobs as its guest reads them: the owner's
// rows without the owner's news, the coder and its editor leading inside the
// share where the link opens them and nowhere where it does not.
func (s *Server) guestJobViews(g *guest, id string, all bool) ([]render.AssistantJobView, int) {
	jobs, older := s.assistantJobViews(id, all)
	lead := s.guestLead(g)
	for i := range jobs {
		jobs[i].URL, jobs[i].EditorURL = lead(jobs[i].URL), lead(jobs[i].EditorURL)
		jobs[i].News = false
	}
	return jobs, older
}

// guestTriggersData are an assistant's triggers as its guest reads them: the
// owner's rows without their condition and without a way to change one, a
// paused one as standing, the coder a row waits for leading inside the share
// where the link shows it.
func (s *Server) guestTriggersData(g *guest, id string, all bool) render.AssistantTriggersData {
	data := s.assistantTriggersData(render.Page{Access: g.access}, id, all)
	data.URL = ""
	lead := s.guestLead(g)
	for i := range data.Triggers {
		data.Triggers[i].EditURL = ""
		data.Triggers[i].Condition = render.TriggerConditionView{}
		if data.Triggers[i].Paused {
			data.Triggers[i].Paused, data.Triggers[i].State = false, string(assistant.TriggerStanding)
		}
		data.Triggers[i].TargetURL = lead(data.Triggers[i].TargetURL)
	}
	return data
}

// guestAssistantCards are the rows of the link's assistants that stand, the
// owner's rows in the owner's order with what each is doing, every one
// leading inside the share. The owner's news stays the owner's.
func (s *Server) guestAssistantCards(g *guest) []render.AssistantCard {
	on := s.shareHelpers(g.share)
	if len(on) == 0 {
		return nil
	}
	var cards []render.AssistantCard
	for _, card := range s.assistantCards() {
		if slices.Contains(on, card.ID) {
			card.URL, card.News = guestAssistantURL(g, card.ID), false
			cards = append(cards, card)
		}
	}
	return cards
}

// guestAssistantsCtx is the owner's list column of a guest's assistants for
// the page at path below the link's address, its row marked, without the
// controls that make or keep one: no menu, no grip, no memory and no new
// assistant.
func (s *Server) guestAssistantsCtx(g *guest, path string) *render.AssistantCtxData {
	return &render.AssistantCtxData{
		Page:       render.Page{Access: g.access},
		Path:       path,
		Assistants: s.guestAssistantCards(g),
		ActiveID:   strings.TrimPrefix(path, "/assistants/"),
	}
}

// handleShareAssistantStream is the conversation stream of a guest, the
// owner's stream loop with guestFrames for its frames. It ends when the
// assistant leaves the link, by a removal, a revoke, the expiry or its
// deletion.
func (s *Server) handleShareAssistantStream(c *gin.Context) {
	g, _ := guestOf(c)
	id := g.assistant.ID
	ctx, cancel := s.followShare(c.Request.Context(), g, func(sh share.Share) bool {
		_, ok := s.liveShareAssistant(sh, id)
		return ok
	})
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	s.streamConversation(c, id, s.guestFrames(g))
}

// guestFrames is guestFrame, and the assistant's picks for a guest who may
// write, whose page shows them in the ring's menu. The link is read for each
// of these frames, Write may be taken away while the stream is open.
func (s *Server) guestFrames(g *guest) conversationFrame {
	return func(inst assistant.Instance, ev assistant.StreamEvent) (assistant.StreamEvent, bool) {
		if ev.Kind != assistant.FrameModels || ev.Models == nil {
			return guestFrame(inst, ev)
		}
		current, ok := s.shares.Current(g.share)
		if !ok || !render.GuestAccess(g.base, current, share.KindAssistant, inst.ID).Can(share.Write) {
			return assistant.StreamEvent{}, false
		}
		picks := s.modelsFrame(inst.CoderID, *ev.Models)
		return assistant.StreamEvent{Kind: ev.Kind, Models: &picks}, true
	}
}

// guestFrame is what a guest's stream carries of a conversation frame, chosen
// by kind and by field: the answer being written, with every link into the
// cockpit taken out until the finished message brings the ones the share
// opens, since when the turn runs, the name of a tool at work, the signals
// that the thread moved, the pins, and the ping. Any kind the owner's stream
// gains later stays with the owner, the picks go through guestFrames alone.
func guestFrame(_ assistant.Instance, ev assistant.StreamEvent) (assistant.StreamEvent, bool) {
	switch ev.Kind {
	case assistant.FrameStart, assistant.FrameDelta, assistant.FrameHTML:
		return assistant.StreamEvent{Kind: ev.Kind, MessageID: ev.MessageID, Text: ev.Text, HTML: string(guestAnchors(template.HTML(ev.HTML), "", nil)), Since: ev.Since}, true
	case assistant.FrameTool:
		return assistant.StreamEvent{Kind: ev.Kind, MessageID: ev.MessageID, Text: ev.Text}, true
	case assistant.FrameEnd, assistant.FrameMessage, assistant.FrameGone, assistant.FramePing:
		return assistant.StreamEvent{Kind: ev.Kind, MessageID: ev.MessageID}, true
	case assistant.FramePins:
		return assistant.StreamEvent{Kind: ev.Kind, Pins: ev.Pins}, true
	}
	return assistant.StreamEvent{}, false
}

// handleShareAssistantMedia serves a file of a shared conversation: one that
// a message of it links, read inside that assistant's workspace. The Files tab
// serves the others. A file the assistant wrote may be HTML or SVG, and it is
// served from the cockpit's own origin, so a guest's copy is sandboxed.
func (s *Server) handleShareAssistantMedia(c *gin.Context) {
	g, _ := guestOf(c)
	rel, ok := assistant.CleanWorkspaceRel(strings.TrimPrefix(c.Param("path"), "/"))
	if !ok || !s.guestLinksFile(g.assistant, rel) {
		s.handleNotFound(c)
		return
	}
	if err := serveWorkspaceFile(c, s.workspace.Files(g.assistant.ID), rel, true); err != nil {
		s.handleNotFound(c)
	}
}

// guestLinksFile answers whether a message of the conversation links the
// file at rel, a path inside the workspace. A guest reaches every message a
// batch at a time, so a file is reachable exactly when a message shows it.
// Each message's files are read once for what it holds: by the render that
// showed it, or here for one no guest render showed yet.
func (s *Server) guestLinksFile(inst assistant.Instance, rel string) bool {
	files := s.workspace.Files(inst.ID)
	known := s.guestFiles.of(inst.ID)
	now := make(map[string]chatFileSet, len(inst.Messages))
	found := false
	for _, m := range inst.Messages {
		set := chatFileSet{sum: messagePrint(m)}
		if old, ok := known[m.ID]; ok && old.sum == set.sum {
			set.files = old.files
		} else {
			set.files = map[string]bool{}
			view := s.messageView(inst.ID, m, false, false, inst.CoderID, "", chatMedia{files: files, linked: set.files})
			guestViewAnchors(&view, "", nil)
			paths := &pathLinker{media: chatMedia{files: files, linked: set.files}}
			budget := copyLinkBudget
			linkChatView(&view, &budget, paths.linkedText)
		}
		now[m.ID] = set
		found = found || set.files[rel]
	}
	s.guestFiles.keep(inst.ID, now)
	return found
}

// chatFiles remembers, by assistant and message, the files a guest's render
// of the message linked and the print of the message that render read.
type chatFiles struct {
	mu   sync.Mutex
	sets map[string]map[string]chatFileSet
}

type chatFileSet struct {
	sum   uint64
	files map[string]bool
}

func (f *chatFiles) of(id string) map[string]chatFileSet {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.sets[id])
}

func (f *chatFiles) put(id, message string, set chatFileSet) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sets == nil {
		f.sets = map[string]map[string]chatFileSet{}
	}
	if f.sets[id] == nil {
		f.sets[id] = map[string]chatFileSet{}
	}
	f.sets[id][message] = set
}

// keep replaces what is known of an assistant with the messages its thread
// holds now, so a message that left takes its files along.
func (f *chatFiles) keep(id string, sets map[string]chatFileSet) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sets == nil {
		f.sets = map[string]map[string]chatFileSet{}
	}
	f.sets[id] = sets
}

func (f *chatFiles) drop(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sets, id)
}

// messagePrint is a hash of what a render of a message reads of it: its id,
// its text, its state and its files.
func messagePrint(m assistant.Message) uint64 {
	h := fnv.New64a()
	for _, part := range []string{m.ID, string(m.Role), string(m.State), m.Content} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	for _, a := range m.Attachments {
		h.Write([]byte(a.Name))
		h.Write([]byte{0})
		h.Write([]byte(a.Path))
		h.Write([]byte{0})
	}
	for _, q := range m.Quotes {
		for _, part := range []string{q.MessageID, q.File, string(q.Role), q.Author, q.Headline, q.NoteSource, q.NoteVerdict, q.Text, q.Comment} {
			h.Write([]byte(part))
			h.Write([]byte{0})
		}
		if q.Whole {
			h.Write([]byte{1})
		} else {
			h.Write([]byte{0})
		}
	}
	return h.Sum64()
}

// guestChatViews renders the messages of the conversation from the one at
// from up to the one at to for a guest, each at its place in the whole
// thread: no retry, no speaker, pins without their control, and Owner where
// the owner reads You. Where the link grants writing, a message can be quoted,
// an open question answered and a waiting message of their own link taken
// back. The files the messages link are served under the link's address and
// loaded only once they are needed. A path of the cockpit a message links
// leads inside the share where the link opens its target and is plain text
// where it does not. A project's path links its file there when the project
// is on the link, a coder's id its page when the link shows the coder. The
// files each message links are noted for guestLinksFile.
func (s *Server) guestChatViews(g *guest, inst assistant.Instance, from, to int) []render.AssistantMessageView {
	views := make([]render.AssistantMessageView, 0, to-from)
	sets := make([]chatFileSet, 0, to-from)
	pageBase := guestAssistantURL(g, inst.ID)
	media := s.guestMedia(inst.ID, pageBase)
	pins := s.assistants.Pins(inst)
	blocked := s.assistantBlockedReason(inst) != ""
	writes := !blocked && g.access.Can(share.Write)
	var answering choicesAnswering
	if writes {
		answering = choicesAnswering{instanceID: inst.ID, base: pageBase}
	}
	for i := from; i < to; i++ {
		m := inst.Messages[i]
		set := chatFileSet{sum: messagePrint(m), files: map[string]bool{}}
		view := s.messageView(inst.ID, m, false, false, inst.CoderID, pageBase, media.noting(set.files))
		sets = append(sets, set)
		view.AudioURL = ""
		view.Waiting = view.Queued && !blocked
		view.CanQuote = writes && quotable(m)
		view.CanDiscard = writes && view.Queued && m.Through(g.share.ID)
		guestWording(&view, m)
		view.Pin = pinView(m, pins, false)
		answerChoices(&view, inst.Messages, i, answering)
		views = append(views, view)
	}
	reach := s.guestReach(g)
	for i := range views {
		guestViewAnchors(&views[i], g.base, reach)
	}
	on := guestProjectNames(s.guestProjects(g))
	paths := s.mediaPathLinker(media)
	paths.base = g.base
	paths.allowed = func(name string) bool { return slices.Contains(on, name) }
	budget := copyLinkBudget
	for i := len(views) - 1; i >= 0; i-- {
		paths.media.linked = sets[i].files
		linkChatView(&views[i], &budget, paths.linkedText)
		s.guestFiles.put(inst.ID, inst.Messages[from+i].ID, sets[i])
	}
	linkChatViews(views, newCoderLinker(s.guestShownCoders(g), g.base).linkedText)
	return views
}

// guestMedia opens a file in a new tab as its sandboxed bytes, a guest has no
// editor of the workspace.
func (s *Server) guestMedia(instanceID, base string) chatMedia {
	return chatMedia{files: s.workspace.Files(instanceID), base: base + "/media/", lazy: true, open: func(rel string) string {
		return base + "/files/raw/" + escapeMediaPath(rel)
	}}
}

func (m chatMedia) noting(linked map[string]bool) chatMedia {
	m.linked = linked
	return m
}

// What a guest reads where the owner reads You: who wrote a message, and that
// an answer or a compaction was stopped.
const (
	guestOwner             = "Owner"
	guestStopped           = "This answer was stopped."
	guestCompactionStopped = "The compaction was stopped."
)

// guestWording names the owner on their messages and on the quotes of them,
// and words a stop for a guest. It goes by the message's state, the sentence
// for the owner is stored with the message.
func guestWording(view *render.AssistantMessageView, m assistant.Message) {
	if view.User && view.From == nil {
		view.Author = guestOwner
	}
	for i, q := range m.Quotes {
		if q.Role == assistant.RoleUser && q.Author == "" {
			view.Quotes[i].Author = guestOwner
		}
	}
	if m.State != assistant.StateCancelled {
		return
	}
	if view.Error != "" {
		view.Error = guestStopped
	}
	if view.Compact != nil {
		view.Compact.Line = guestCompactionStopped
	}
}

func guestViewAnchors(view *render.AssistantMessageView, base string, reach func(string) (string, bool)) {
	view.HTML = guestAnchors(view.HTML, base, reach)
	for j := range view.Parts {
		view.Parts[j].HTML = guestAnchors(view.Parts[j].HTML, base, reach)
	}
}

// guestReach leads an owner's address into the share where the guest's link
// opens its target: a coder's page when the link shows the coder, a
// project's editor when the project is on the link. Any other answers false.
func (s *Server) guestReach(g *guest) func(string) (string, bool) {
	on := guestProjectNames(s.guestProjects(g))
	coders := s.guestShownCoders(g)
	return func(href string) (string, bool) {
		u, err := url.Parse(href)
		if err != nil || !cockpitAddress(href) {
			return "", false
		}
		parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		switch {
		case len(parts) == 2 && parts[0] == "coders" && slices.Contains(coders, parts[1]):
			return g.base + "/coders/" + url.PathEscape(parts[1]), true
		case len(parts) == 3 && parts[0] == "projects" && parts[2] == "editor" && slices.Contains(on, parts[1]):
			return g.base + u.RequestURI(), true
		}
		return "", false
	}
}

// guestLead is guestReach for an address a view model carries: where it
// leads inside the share, empty where it leads nowhere.
func (s *Server) guestLead(g *guest) func(string) string {
	reach := s.guestReach(g)
	return func(href string) string {
		to, _ := reach(href)
		return to
	}
}

// guestAnchors takes the cockpit's own links out of rendered HTML for a guest:
// an address under base stays, one reach maps into the share is led there,
// and every other path of the cockpit leaves its text without the link. A
// link that names a host stays as it is, also one naming the cockpit's own,
// which leads a guest to the login.
func guestAnchors(fragment template.HTML, base string, reach func(string) (string, bool)) (out template.HTML) {
	defer recoverLinks(func() { out = template.HTML(template.HTMLEscapeString(string(fragment))) })
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(string(fragment)))
	var dropped []bool
	for {
		switch z.Next() {
		case html.ErrorToken:
			return template.HTML(b.String())
		case html.StartTagToken:
			raw := string(z.Raw())
			token := z.Token()
			if token.Data != "a" {
				b.WriteString(raw)
				continue
			}
			keep := true
			for i, attr := range token.Attr {
				if attr.Key != "href" || !cockpitAddress(attr.Val) || (base != "" && strings.HasPrefix(attr.Val, base+"/")) {
					continue
				}
				keep = false
				if reach != nil {
					if to, ok := reach(attr.Val); ok {
						token.Attr[i].Val, keep = to, true
					}
				}
			}
			dropped = append(dropped, !keep)
			if keep {
				b.WriteString(token.String())
			}
			continue
		case html.EndTagToken:
			name, _ := z.TagName()
			if string(name) != "a" || len(dropped) == 0 {
				break
			}
			drop := dropped[len(dropped)-1]
			dropped = dropped[:len(dropped)-1]
			if !drop {
				b.Write(z.Raw())
			}
			continue
		}
		b.Write(z.Raw())
	}
}

// cockpitAddress reports a path from the cockpit's root, an address that
// names no host.
func cockpitAddress(href string) bool {
	href = strings.TrimSpace(href)
	return strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//") && !strings.HasPrefix(href, `/\`)
}
