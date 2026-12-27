package web

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/forge"
)

// assistantTriggerSpec reads a trigger's fields out of the form both surfaces
// post. A field the request does not carry is one nobody named, which on a
// create takes the default and on an edit leaves what stands, so the two ways
// in share one reading and one meaning. stood is the trigger an edit changes,
// the zero one for a create: its source is what the trigger reacts to when the
// request does not say (an edit never moves it), and the terminals and the
// project it already names keep what they were stored with instead of being
// looked up again, a coder that stopped is still a terminal this trigger
// waits for and a project gone is still the one it waits on.
func (s *Server) assistantTriggerSpec(c *gin.Context, stood assistant.Trigger) (assistant.TriggerSpec, error) {
	source := stood.Source
	files := c.PostFormArray("file")
	if len(files) > 0 && !s.localCall(c) {
		return assistant.TriggerSpec{}, errors.New("Only the command line hands files to a trigger.")
	}
	spec := assistant.TriggerSpec{
		Files:    files,
		Event:    c.PostForm("event"),
		Spec:     c.PostForm("spec"),
		Timezone: c.PostForm("timezone"),
		Task:     c.PostForm("task"),
	}
	// The model and the effort are optional and an empty one is a value, the
	// assistant default: the page's selects post on every save and `default`
	// posts the empty field, while a request without one leaves what stands.
	spec.Model, spec.ModelSet = c.GetPostForm("model")
	spec.Effort, spec.EffortSet = c.GetPostForm("effort")
	spec.CoderID, spec.CoderSet = c.GetPostForm("coder")
	// The name is optional and an empty one is a value: the page posts the
	// field on every save, so clearing it is saying so, while a request
	// without the field named nothing and leaves what stands.
	if raw, ok := c.GetPostForm("name"); ok {
		spec.Name, spec.NameSet = raw, true
	}
	if kind, err := assistant.ParseEventOption(spec.Event); err == nil {
		source = kind.Source
	}
	// Several terminals fire it, and the mode says whether any of them does or
	// every one of them has to, which is a barrier. The page's select posts the
	// mode, `--all` posts it too.
	if raw, ok := c.GetPostForm("mode"); ok {
		spec.All, spec.AllSet = strings.EqualFold(strings.TrimSpace(raw), "all"), true
	}
	if raw, ok := c.GetPostFormArray("once"); ok {
		spec.OnceSet = true
		spec.Once = slices.ContainsFunc(raw, func(v string) bool { return strings.TrimSpace(v) != "" })
	}
	// A pipeline or review event names a project the cockpit binds to a
	// forge, the one way its pipelines and its change requests are ever
	// read. On any other event the reactor refuses the field, whatever it
	// names.
	if raw, ok := c.GetPostForm("project"); ok {
		spec.Project = strings.TrimSpace(raw)
		if source == assistant.EventForge && spec.Project != "" && spec.Project != stood.Project {
			if err := s.triggerForgeProject(spec.Project); err != nil {
				return spec, err
			}
		}
	}
	if raw, ok := c.GetPostForm("branch"); ok {
		spec.Branch, spec.BranchSet = strings.TrimSpace(raw), true
		if refusal := forge.BranchRefusal(spec.Branch); refusal != "" {
			return spec, errors.New(refusal)
		}
	}
	if raw, ok := c.GetPostFormArray("terminal"); ok {
		spec.TargetsSet = true
		for _, one := range raw {
			terminal := s.coderID(one)
			if terminal == "" {
				continue
			}
			target := assistant.TriggerTarget{Terminal: terminal}
			// A coder target is named here, where the running coders are; a job
			// target takes its name from the job, which the reactor reads.
			if source == assistant.EventCoder && !slices.Contains(stood.Terminals(), terminal) {
				running, err := s.assistantSteerTarget(terminal)
				if err != nil {
					return spec, err
				}
				target.Name = running.Name
			}
			spec.Targets = append(spec.Targets, target)
		}
	}
	// The expiry is a span either way in, and the two ways write it
	// differently: a command writes one word, `8h` or `never`, while the form
	// asks for a number with the unit beside it and says none in that same
	// select. So the unit is what the reading starts from, the number carries
	// it where there is one, and both ways end in one span and one parser.
	until := strings.TrimSpace(c.PostForm("until"))
	if unit := strings.TrimSpace(c.PostForm("untilUnit")); strings.EqualFold(unit, triggerNoExpiry) {
		// The number is disabled while that entry stands, so whatever it
		// carried says nothing: the select is the answer.
		until = triggerNoExpiry
	} else if until != "" {
		until += unit
	}
	if until != "" {
		if strings.EqualFold(until, triggerNoExpiry) {
			spec.Never = true
		} else {
			span, err := parseSpan(until)
			if err != nil {
				return spec, fmt.Errorf("The expiry %q cannot be read: a span like 8h, 90m or 2d, or never.", until)
			}
			spec.Until = span
		}
	}
	if raw := strings.TrimSpace(c.PostForm("batch")); raw != "" {
		batch, err := parseSpan(raw)
		if err != nil {
			return spec, fmt.Errorf("The batch window %q cannot be read: a span like 30s or 2m, or 0.", raw)
		}
		spec.Batch, spec.BatchSet = batch, true
	}
	return spec, postedCondition(c, &spec)
}

// triggerForgeProject checks the project a forge trigger names: one the
// cockpit knows by that name, bound to a forge by its origin or by hand.
// A host without a token is no refusal, a token is added later.
func (s *Server) triggerForgeProject(name string) error {
	if len(name) > maxProjectName {
		return fmt.Errorf("A project name has at most %d bytes.", maxProjectName)
	}
	p, err := s.projects.FindByName(name)
	if err != nil || p.Name != name {
		return fmt.Errorf("No project is called %q.", name)
	}
	if !p.GitRepo {
		return errors.New(forgeRefused(p))
	}
	if s.forge == nil {
		return errors.New("This cockpit binds no project to a forge.")
	}
	bindings, err := s.forge.Bindings()
	if err != nil {
		return err
	}
	if _, ok := bindings.Bind(forgeOwner(p), p.GitOriginRaw); !ok {
		return forgeUnbound(p, bindings)
	}
	return nil
}

// parseSpan reads a span the way a person writes one: what time.ParseDuration
// takes, plus days.
func parseSpan(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if strings.HasSuffix(raw, "d") {
		days, err := strconv.ParseFloat(strings.TrimSuffix(raw, "d"), 64)
		if err != nil || days < 0 {
			return 0, errors.New("not a span")
		}
		return time.Duration(days * float64(24*time.Hour)), nil
	}
	if n, err := strconv.Atoi(raw); err == nil {
		// A bare number is seconds, which is what the page's batch field
		// posts.
		if n < 0 {
			return 0, errors.New("not a span")
		}
		return time.Duration(n) * time.Second, nil
	}
	span, err := time.ParseDuration(raw)
	if err != nil || span < 0 {
		return 0, errors.New("not a span")
	}
	return span, nil
}
