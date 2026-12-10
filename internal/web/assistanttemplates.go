package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// SetMessageTemplates hands the server the store of the message templates.
func (s *Server) SetMessageTemplates(templates *assistant.MessageTemplates) {
	s.templates = templates
}

// handleAssistantTemplates serves the message templates: the list body of
// the templates sheet, which pulls it on every open, or as JSON the list a
// composer's picker offers, in its order, the ones used last marked recent.
func (s *Server) handleAssistantTemplates(c *gin.Context) {
	if wantsJSON(c.Request) {
		picks := s.templates.Picks()
		out := make([]gin.H, 0, len(picks))
		for _, t := range picks {
			out = append(out, gin.H{"slug": t.Slug, "title": t.Title, "text": t.Text, "recent": t.Recent})
		}
		c.JSON(http.StatusOK, out)
		return
	}
	list := s.templates.List()
	data := render.AssistantTemplatesData{
		Page:      render.Page{CSRFToken: s.csrfToken(c)},
		MaxTitle:  assistant.MaxTemplateTitle,
		MaxTextKB: assistant.MaxPromptBytes / 1024,
		MaxCount:  assistant.MaxTemplates,
	}
	for _, t := range list {
		data.Templates = append(data.Templates, render.AssistantTemplate{Slug: t.Slug, Title: t.Title, Text: t.Text})
	}
	c.HTML(http.StatusOK, "assistant_templates_content.gohtml", data)
}

// handleAssistantTemplatesSave adds, edits and deletes a template, and marks
// one a picker inserted as used. A refusal names the field it is about, so
// the sheet says it there and keeps what was typed.
func (s *Server) handleAssistantTemplatesSave(c *gin.Context) {
	var (
		slug string
		done string
		err  error
	)
	switch strings.TrimSpace(c.PostForm("form")) {
	case "delete":
		done, err = "Template deleted.", s.templates.Delete(strings.TrimSpace(c.PostForm("slug")))
	case "use":
		slug = strings.TrimSpace(c.PostForm("slug"))
		err = s.templates.Use(slug)
	case "save":
		var saved assistant.MessageTemplate
		saved, err = s.templates.Save(strings.TrimSpace(c.PostForm("slug")), c.PostForm("title"), c.PostForm("text"))
		done, slug = "Template saved.", saved.Slug
	default:
		s.renderError(c, http.StatusBadRequest, "Unknown action", "That action isn't available on this page.")
		return
	}
	if err != nil {
		field, message := templateRefusal(err)
		if wantsJSON(c.Request) {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": message, "field": field})
			return
		}
		s.renderError(c, http.StatusUnprocessableEntity, "Template unchanged", message)
		return
	}
	if wantsJSON(c.Request) {
		c.JSON(http.StatusOK, gin.H{"saved": true, "slug": slug})
		return
	}
	s.redirectWithFlash(c, "/assistants", done, "")
}

// templateRefusal words a refused template and names the form field it is
// about, none when it is about no single one.
func templateRefusal(err error) (field, message string) {
	switch {
	case errors.Is(err, assistant.ErrTemplateTitleMissing):
		return "title", "A template needs a title."
	case errors.Is(err, assistant.ErrTemplateTitleTooLong):
		return "title", fmt.Sprintf("Keep the title to %d characters.", assistant.MaxTemplateTitle)
	case errors.Is(err, assistant.ErrTemplateTextMissing):
		return "text", "A template needs a text."
	case errors.Is(err, assistant.ErrTemplateTextTooLong):
		return "text", fmt.Sprintf("That text is too long for a message. Keep it under %d KB.", assistant.MaxPromptBytes/1024)
	case errors.Is(err, assistant.ErrTemplatesFull):
		return "", fmt.Sprintf("%d templates are the most there can be. Delete one to add another.", assistant.MaxTemplates)
	case errors.Is(err, assistant.ErrTemplateUnknown):
		return "", "That template does not exist."
	default:
		return "", "The templates could not be changed."
	}
}
