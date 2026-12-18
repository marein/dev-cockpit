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

func (s *Server) handleAssistantSearch(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(query) > assistant.MaxSearchRunes {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Search for at most %d characters.", assistant.MaxSearchRunes)})
		return
	}
	hits, total := s.assistants.Hits(query)
	data := render.AssistantSearchData{Query: query, More: total - len(hits)}
	for _, hit := range hits {
		view := render.AssistantSearchHit{
			Title:  hit.Title,
			URL:    "/assistants/" + hit.AssistantID,
			Who:    assistantHitWho(hit),
			Before: hit.Before,
			Match:  hit.Match,
			After:  hit.After,
		}
		if hit.MessageID != "" {
			view.URL = "/assistants/" + hit.AssistantID + "?from=" + url.QueryEscape(hit.MessageID) + "#message-" + url.PathEscape(hit.MessageID)
			view.Created = machineTime(hit.CreatedAt)
		}
		data.Hits = append(data.Hits, view)
	}
	c.HTML(http.StatusOK, "assistant_search_hits.gohtml", data)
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
