package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const assistantSearchPath = "/assistants/search"

// handleAssistantSearch answers the rows of the search sheet: every name and
// message of every assistant that carries the word, newest first. A message's
// hit links its thread from that message on, the way a notification links an
// answer, so the page lands on it without a second load however far back it
// lies. A name's hit opens the thread the way the list does.
func (s *Server) handleAssistantSearch(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(query) > assistant.MaxSearchRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Search for at most %d characters.", assistant.MaxSearchRunes)})
		return
	}
	hits, total := s.assistants.Hits(query)
	data := render.AssistantSearchData{Query: query, More: total - len(hits)}
	for _, hit := range hits {
		data.Hits = append(data.Hits, render.AssistantSearchHit{
			Title:   hit.Title,
			URL:     assistantHitURL(hit),
			Who:     assistantHitWho(hit),
			Created: machineTime(hit.CreatedAt),
			Before:  hit.Before,
			Match:   hit.Match,
			After:   hit.After,
		})
	}
	c.HTML(http.StatusOK, "assistant_search_hits.gohtml", data)
}

func assistantHitURL(hit assistant.Hit) string {
	thread := "/assistants/" + url.PathEscape(hit.AssistantID)
	if hit.MessageID == "" {
		return thread
	}
	return thread + "?from=" + url.QueryEscape(hit.MessageID) + "#message-" + url.PathEscape(hit.MessageID)
}

func assistantHitWho(hit assistant.Hit) string {
	switch {
	case hit.MessageID == "":
		return "Name"
	case hit.Role == assistant.RoleUser:
		return "You"
	case hit.Note || hit.Role == assistant.RoleCockpit:
		return "Cockpit"
	default:
		return "Assistant"
	}
}
