package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/askpass"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/project"
)

const (
	settingsTagsNewPath    = settingsTagsPath + "/new"
	settingsTagsEditPath   = settingsTagsPath + "/edit"
	settingsTagsDeletePath = settingsTagsPath + "/delete"
	settingsTagsMergePath  = settingsTagsPath + "/merge"
	maxTagJSONBody         = 64 << 10
)

const (
	settingsTagsLocalRefusal = "The tags settings form is for the browser alone. Use the tag commands."
	tagDeleteWarning         = "The tag is removed from every project carrying it. This cannot be undone."
)

type tagView struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type tagStateView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Color    string   `json:"color"`
	Projects []string `json:"projects"`
}

type tagNewRequest struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

type tagEditRequest struct {
	Tag   string  `json:"tag"`
	Name  *string `json:"name"`
	Color *string `json:"color"`
}

type projectTagsSetRequest struct {
	Tags   []string `json:"tags"`
	Add    []string `json:"add"`
	Remove []string `json:"remove"`
	Clear  bool     `json:"clear"`
}

type tagMergeRequest struct {
	From []string `json:"from"`
	Into string   `json:"into"`
}

func tagViews(tags []project.Tag) []tagView {
	out := make([]tagView, 0, len(tags))
	for _, tag := range tags {
		out = append(out, tagView{ID: tag.ID, Name: tag.Name, Color: tag.Color})
	}
	return out
}

func tagErrorStatus(err error) int {
	switch {
	case errors.Is(err, project.ErrTagNotFound), errors.Is(err, project.ErrMissing):
		return http.StatusNotFound
	case errors.Is(err, project.ErrTagExists), errors.Is(err, project.ErrTagMergeRequired):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

func decodeBoundedJSON(c *gin.Context, dst any) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxTagJSONBody)
	dec := json.NewDecoder(c.Request.Body)
	if err := dec.Decode(dst); err != nil {
		return errors.New("The request body could not be read.")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("The request body could not be read.")
	}
	return nil
}

func (s *Server) handleTagsListJSON(c *gin.Context) {
	states, err := s.projects.TagStates()
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	out := make([]tagStateView, 0, len(states))
	for _, state := range states {
		projects := state.Projects
		if projects == nil {
			projects = []string{}
		}
		out = append(out, tagStateView{
			ID:       state.ID,
			Name:     state.Name,
			Color:    state.Color,
			Projects: projects,
		})
	}
	c.JSON(http.StatusOK, gin.H{"tags": out})
}

func (s *Server) handleTagNew(c *gin.Context) {
	var req tagNewRequest
	if err := decodeBoundedJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tag, err := s.projects.CreateTag(req.Name, req.Color)
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	s.publishProjects()
	c.JSON(http.StatusOK, gin.H{"tag": tagView{ID: tag.ID, Name: tag.Name, Color: tag.Color}})
}

func (s *Server) handleTagEdit(c *gin.Context) {
	var req tagEditRequest
	if err := decodeBoundedJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	before, after, changed, err := s.projects.EditTag(req.Tag, req.Name, req.Color)
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	if changed {
		s.publishProjects()
	}
	c.JSON(http.StatusOK, gin.H{
		"before":  tagView{ID: before.ID, Name: before.Name, Color: before.Color},
		"tag":     tagView{ID: after.ID, Name: after.Name, Color: after.Color},
		"changed": changed,
	})
}

func (s *Server) handleProjectTagsSet(c *gin.Context) {
	p, err := s.projects.FindByName(c.Param("name"))
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	if err := project.TagsRefused(p); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var req projectTagsSetRequest
	if err := decodeBoundedJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	hasReplace := req.Tags != nil
	hasPatch := len(req.Add) > 0 || len(req.Remove) > 0
	switch {
	case req.Clear && (hasReplace || hasPatch):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Send tags to replace, clear, or add and remove, not together."})
		return
	case hasReplace && hasPatch:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Send tags to replace, or add and remove, not both."})
		return
	case !req.Clear && !hasReplace && !hasPatch:
		c.JSON(http.StatusBadRequest, gin.H{"error": "Send tags to set, add or remove to update, or clear to remove every tag."})
		return
	}
	var tags []project.Tag
	if hasPatch {
		tags, err = s.projects.UpdateProjectTags(p, req.Add, req.Remove)
	} else {
		tags, err = s.projects.ReplaceProjectTags(p, req.Tags)
	}
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	s.publishProjects()
	c.JSON(http.StatusOK, gin.H{"project": p.Name, "tags": tagViews(tags)})
}

func (s *Server) tagDeleteKind() deleteKind {
	return deleteKind{
		ID:      approvalTagDelete,
		Plural:  "tags",
		Warning: tagDeleteWarning,
		Resolve: func(raw string) (deleteTarget, error) {
			state, err := s.projects.FindTagState(raw)
			if err != nil {
				return deleteTarget{}, err
			}
			return s.tagTarget(state), nil
		},
	}
}

func (s *Server) tagTarget(state project.TagState) deleteTarget {
	name := state.Name
	projects := "none"
	if len(state.Projects) > 0 {
		projects = strings.Join(state.Projects, ", ")
	}
	details := []askpass.Detail{
		{Label: "Tag", Value: state.Name},
		{Label: "Color", Value: state.Color},
		{Label: "Projects", Value: projects},
	}
	return deleteTarget{
		Key:     state.ID,
		Name:    "tag " + state.Name,
		Details: details,
		Item: askpass.Detail{
			Icon:  "tag",
			Value: state.Name,
			ID:    state.Color,
			Place: strings.Join(state.Projects, ", "),
		},
		Delete: func(wait bool) (string, []string, error) {
			deleted, err := s.projects.DeleteTag(name)
			if err != nil {
				if errors.Is(err, project.ErrTagNotFound) {
					return "", nil, errors.New("the tag no longer exists")
				}
				return "", nil, err
			}
			s.publishProjects()
			outcome := assistant.TagDeleted(deleted.Name, deleted.Color, deleted.Projects)
			if wait {
				return outcome.Note, nil, nil
			}
			return outcome.Plain, nil, nil
		},
	}
}

func (s *Server) handleTagMerge(c *gin.Context) {
	local := s.localCall(c)
	var owner string
	if local {
		var err error
		if owner, err = s.assistantCaller(c); err != nil {
			c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
			return
		}
	}
	var req tagMergeRequest
	if err := decodeBoundedJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	plan, err := s.projects.PlanTagMerge(req.From, req.Into)
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	if local && s.askApproval(c, s.tagMergeApproval(owner, plan)) {
		return
	}
	merged, err := s.projects.MergeTags(req.From, req.Into)
	if err != nil {
		c.JSON(tagErrorStatus(err), gin.H{"error": err.Error()})
		return
	}
	s.publishProjects()
	removed := make([]tagView, 0, len(merged.Sources))
	for _, src := range merged.Sources {
		removed = append(removed, tagView{ID: src.ID, Name: src.Name, Color: src.Color})
	}
	affected := merged.Affected
	if affected == nil {
		affected = []string{}
	}
	c.JSON(http.StatusOK, gin.H{
		"merged":   tagMergedOutcome(merged).Plain,
		"into":     tagView{ID: merged.Into.ID, Name: merged.Into.Name, Color: merged.Into.Color},
		"removed":  removed,
		"projects": affected,
	})
}

func (s *Server) tagMergeApproval(owner string, plan project.TagMergeResult) approval.Request {
	what := fmt.Sprintf("Merge tag %s into %s", plan.Sources[0].Name, plan.Into.Name)
	warning := "Every project carrying it gets the target tag, and the source tag is removed. This cannot be undone."
	if len(plan.Sources) > 1 {
		what = fmt.Sprintf("Merge %d tags into %s", len(plan.Sources), plan.Into.Name)
		warning = "Every project carrying a source tag gets the target tag, and the source tags are removed. This cannot be undone."
	}
	affected := "none"
	if len(plan.Affected) > 0 {
		affected = strings.Join(plan.Affected, ", ")
	}
	details := []askpass.Detail{{As: askpass.AsWarning, Value: warning}}
	sourceNames := make([]string, 0, len(plan.Sources))
	sourceIDs := make([]string, 0, len(plan.Sources))
	for _, src := range plan.Sources {
		sourceNames = append(sourceNames, src.Name)
		sourceIDs = append(sourceIDs, src.ID)
	}
	if len(plan.Sources) == 1 {
		src := plan.Sources[0]
		details = append(details,
			askpass.Detail{Label: "Merge", Value: fmt.Sprintf("%s (%s)", src.Name, src.Color)},
			askpass.Detail{Label: "Into", Value: fmt.Sprintf("%s (%s)", plan.Into.Name, plan.Into.Color)},
			askpass.Detail{Label: "Projects", Value: affected},
		)
	} else {
		details = append(details,
			askpass.Detail{Label: "Into", Value: fmt.Sprintf("%s (%s)", plan.Into.Name, plan.Into.Color)},
			askpass.Detail{Label: "Projects", Value: affected},
		)
		for _, src := range plan.Sources {
			details = append(details, askpass.Detail{
				Label: "Merge",
				As:    askpass.AsItem,
				Icon:  "tag",
				Value: src.Name,
				ID:    src.Color,
				Place: strings.Join(src.Projects, ", "),
			})
		}
	}
	slices.Sort(sourceIDs)
	intoName := plan.Into.Name
	return approval.Request{
		Owner:   owner,
		Kind:    approvalTagMerge,
		Key:     strings.Join(sourceIDs, "\n") + "\x00" + plan.Into.ID,
		What:    what,
		Details: details,
		Run: func() (string, error) {
			merged, err := s.projects.MergeTags(sourceNames, intoName)
			if err != nil {
				return "", err
			}
			s.publishProjects()
			return tagMergedOutcome(merged).Note, nil
		},
	}
}

func tagMergedOutcome(merged project.TagMergeResult) assistant.ForgeOutcome {
	names := make([]string, 0, len(merged.Sources))
	for _, src := range merged.Sources {
		names = append(names, src.Name)
	}
	return assistant.TagsMerged(names, merged.Into.Name, merged.Into.Color, merged.Affected)
}
