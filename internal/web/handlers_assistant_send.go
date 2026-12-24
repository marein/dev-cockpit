package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/activity"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/filesystem"
)

// uploadEnvelope is what a multipart request costs on top of the file itself:
// boundaries, headers, the field names. One megabyte is far more than that and
// keeps the two caps from disagreeing at the edge.
const uploadEnvelope = 1 << 20

// maxUploadBytes bounds one attached file. There is only one number for this,
// the request cap, so raising it raises both: a file the browser accepts is a
// request the server accepts. The envelope keeps the generic body limit from
// firing first, which would replace the friendly per file message with the
// blunt one.
func (s *Server) maxUploadBytes() int64 {
	limit := s.cfg.MaxRequestBodySize - uploadEnvelope
	if limit < 0 {
		return 0
	}
	return limit
}

// assistantWriteGuard refuses a turn in an assistant whose composer is off.
// The page already hides the input, this is the same rule for a tab that has
// been open since before the coder went missing.
func (s *Server) assistantWriteGuard(id string) error {
	current, err := s.assistants.Get(id)
	if err != nil {
		return err
	}
	if reason := s.assistantBlockedReason(current); reason != "" {
		return errors.New(reason)
	}
	return nil
}

func (s *Server) assistantSend(c *gin.Context, id string) {
	if err := s.assistantWriteGuard(id); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	if s.localCall(c) {
		s.assistantPrompt(c, id)
		return
	}
	attachments, err := s.assistantAttachments(id, c.PostFormArray("attachment"))
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	quotes, err := parseQuoteInputs(c.PostForm("quotes"))
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	quotes, refused := s.checkQuotedFiles(id, "", quotes)
	if refused {
		s.assistantActionError(c, id, errQuotedFile)
		return
	}
	run, err := s.assistants.SendWithQuotes(id, c.PostForm("message"), attachments, quotes)
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	// The message took the draft with it, so the other devices empty their
	// composer instead of holding words that are already in the transcript.
	s.publishDraft(id)
	s.assistantRunResponse(c, id, run)
}

// assistantPrompt is a send over the local socket, what `assistant-send-prompt`
// posts: the message goes in as one the user typed, answered now or waiting in
// the queue, and the words the user has not sent yet stay in the composer.
// When to run it is the assistant's instructions' rule, on the user's word
// alone; the server checks the input.
func (s *Server) assistantPrompt(c *gin.Context, id string) {
	run, err := s.assistants.Prompt(id, c.PostForm("message"))
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	s.assistantRunResponse(c, id, run)
}

// assistantDraft stores the unsent composer. It goes through the same write
// guard as a message: a blocked assistant renders no composer, so nothing may
// write into its draft either. A file that is gone drops out of the draft
// instead of failing the save, the words are what the user came back for.
func (s *Server) assistantDraft(c *gin.Context, id string) {
	if err := s.assistantWriteGuard(id); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	names := c.PostFormArray("attachment")
	attachments := make([]assistant.Attachment, 0, len(names))
	for _, name := range names {
		one, err := s.assistantAttachments(id, []string{name})
		if err != nil || len(one) == 0 {
			continue
		}
		attachments = append(attachments, one[0])
	}
	quotes, err := parseQuoteInputs(c.PostForm("quotes"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	quotes, _ = s.checkQuotedFiles(id, "", quotes)
	draft, changed, err := s.assistants.SaveDraftWithQuotes(id, c.PostForm("message"), attachments, quotes)
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	if changed {
		s.publishDraft(id)
	}
	c.JSON(http.StatusOK, gin.H{"saved": true, "updatedAt": draft.UpdatedAt})
}

// publishDraft tells the other devices that this assistant's draft moved.
// The event carries the assistant and nothing else: every page pulls the
// draft itself, the way the tab strip pulls its fragment, so a client applies
// what the server holds instead of what an event once carried.
func (s *Server) publishDraft(instanceID string) {
	s.bus.Publish(eventbus.Event{Type: "draft", Data: map[string]string{"assistant": instanceID}})
	s.kickBots()
}

// handleAssistantDraft serves the stored draft for a device catching up: after
// a save somewhere else, and after the event stream reconnected. The composer
// reads its words and files, an open block its own entry of the answers.
func (s *Server) handleAssistantDraft(c *gin.Context) {
	current, err := s.assistants.Get(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	draft, err := s.assistants.Draft(current.ID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"text":      draft.Text,
		"files":     s.assistantDraftViews(current.ID, draft),
		"quotes":    s.assistantDraftQuoteViews(current, draft),
		"updatedAt": draft.UpdatedAt,
		"answers":   draft.Answers,
	})
}

// assistantAttachments resolves the names the composer uploaded before it sent
// the message. Only files that really sit in this conversation's directory are
// accepted, so a crafted post cannot attach an arbitrary host file.
func (s *Server) assistantAttachments(id string, names []string) ([]assistant.Attachment, error) {
	if len(names) == 0 {
		return nil, nil
	}
	dir, err := s.assistants.UploadDir(id)
	if err != nil {
		return nil, err
	}
	out := make([]assistant.Attachment, 0, len(names))
	for _, raw := range names {
		file, err := filesystem.OpenFile(dir, raw)
		if err != nil {
			return nil, errors.New("An attached file is no longer available.")
		}
		_ = file.Close()
		out = append(out, assistant.Attachment{
			Name:  file.Name,
			Path:  file.Path,
			Media: assistant.MediaKind(file.Name),
			Size:  file.Size,
		})
	}
	return out, nil
}

func (s *Server) assistantRetry(c *gin.Context, id string) {
	if err := s.assistantWriteGuard(id); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	run, err := s.assistants.Retry(id)
	if err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	s.assistantRunResponse(c, id, run)
}

func (s *Server) assistantRunResponse(c *gin.Context, id string, run assistant.Run) {
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"runId": run.RunID, "messageId": run.MessageID, "userMessageId": run.UserMessageID, "replacedId": run.ReplacedID, "title": run.Title, "queued": run.Queued, "since": activity.Mark(run.StartedAt)})
		return
	}
	c.Redirect(http.StatusSeeOther, "/assistants/"+id)
}

// assistantDiscard takes back one message that is still waiting in the queue.
// The service decides under its own lock whether the message still waits, so a
// discard racing the flush is answered instead of dropped.
func (s *Server) assistantDiscard(c *gin.Context, id string) {
	if err := s.assistantWriteGuard(id); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	if err := s.assistants.Discard(id, strings.TrimSpace(c.PostForm("message_id"))); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"discarded": true})
		return
	}
	c.Redirect(http.StatusSeeOther, "/assistants/"+id)
}

func (s *Server) assistantCancel(c *gin.Context, id string) {
	if err := s.assistants.Cancel(id); err != nil {
		s.assistantActionError(c, id, err)
		return
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"status": "cancelled"})
		return
	}
	c.Redirect(http.StatusSeeOther, "/assistants/"+id)
}

// handleAssistantUpload takes the files of the next message. They are stored
// before the message is sent, so the composer can show them and the coder gets
// a real path to open.
func (s *Server) handleAssistantUpload(c *gin.Context) {
	id := c.Param("id")
	if _, err := s.assistants.Get(id); err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return
	}
	dir, err := s.assistants.UploadDir(id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	s.takeUploads(c, dir, func(a assistant.Attachment) gin.H {
		file := gin.H{"url": s.assistantMediaURL(id, a.Path)}
		if width, height := assistantMediaSize(a.Media, a.Path); width > 0 {
			file["width"], file["height"] = width, height
		}
		return file
	})
}

// takeUploads stores the files of a request in dir and answers their names,
// kinds and sizes, each with what more adds.
func (s *Server) takeUploads(c *gin.Context, dir string, more func(assistant.Attachment) gin.H) {
	form, err := c.MultipartForm()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The upload could not be read."})
		return
	}
	files := form.File["file"]
	if len(files) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Pick a file first."})
		return
	}
	saved := make([]gin.H, 0, len(files))
	for _, header := range files {
		if header.Size > s.maxUploadBytes() {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "That file is too large."})
			return
		}
		src, err := header.Open()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "The upload could not be read."})
			return
		}
		attachment, err := s.workspace.SaveUpload(dir, header.Filename, src)
		_ = src.Close()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": userFacingError(c, err)})
			return
		}
		file := more(attachment)
		file["name"], file["media"], file["size"] = attachment.Name, attachment.Media, attachment.Size
		saved = append(saved, file)
	}
	c.JSON(http.StatusOK, gin.H{"files": saved})
}

// assistantDraftViews renders the draft's attachments the way the composer
// stores them, so the chips come back with the text they were attached to. A
// file that no longer resolves is left out instead of turning into a chip that
// points nowhere.
func (s *Server) assistantDraftViews(instanceID string, draft assistant.Draft) []gin.H {
	files := make([]gin.H, 0, len(draft.Attachments))
	for _, a := range draft.Attachments {
		path := s.attachmentPath(instanceID, a)
		url := s.assistantMediaURL(instanceID, path)
		if url == "" {
			continue
		}
		file := gin.H{"name": a.Name, "media": a.Media, "size": a.Size, "url": url}
		if width, height := assistantMediaSize(a.Media, path); width > 0 {
			file["width"], file["height"] = width, height
		}
		files = append(files, file)
	}
	return files
}

// assistantDraftFiles is the same list as the attribute the page renders, so
// the composer starts from the draft without a request of its own.
func (s *Server) assistantDraftFiles(instanceID string, draft assistant.Draft) string {
	files := s.assistantDraftViews(instanceID, draft)
	if len(files) == 0 {
		return ""
	}
	out, err := json.Marshal(files)
	if err != nil {
		return ""
	}
	return string(out)
}
