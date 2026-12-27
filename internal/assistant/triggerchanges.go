package assistant

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// triggerChanges names what an edit moved, in the order the form asks for the
// fields, empty when nothing moved. Reactor.Edit answers it, so the line
// `trigger-edit` prints and the toast the page shows are the one wording.
func triggerChanges(before, after Trigger, copied string) string {
	var out []string
	if before.Name != after.Name {
		if after.Name == "" {
			out = append(out, "no name")
		} else {
			out = append(out, "name "+after.Name)
		}
	}
	if before.Task != after.Task {
		out = append(out, "task")
	}
	if before.CoderID != after.CoderID {
		out = append(out, "coder "+after.CoderID)
	}
	if before.Model != after.Model {
		if after.Global() && after.Model == ModelCLI {
			out = append(out, "the CLI's default model")
		} else if after.Model == "" {
			out = append(out, "the assistant default")
		} else {
			out = append(out, "model "+after.Model)
		}
	}
	if before.Effort != after.Effort {
		switch {
		case after.Effort == "" && after.Model != "":
			out = append(out, "the CLI's level")
		case after.Effort == "":
			out = append(out, "the assistant's effort")
		default:
			out = append(out, "effort "+after.Effort)
		}
	}
	if !slices.Equal(before.Terminals(), after.Terminals()) {
		if len(after.Targets) == 0 {
			out = append(out, "no terminal")
		} else {
			out = append(out, fmt.Sprintf("%d terminal%s", len(after.Targets), plural(len(after.Targets))))
		}
	}
	if before.All != after.All {
		if after.All {
			out = append(out, "all of them")
		} else {
			out = append(out, "any of them")
		}
	}
	if before.Project != after.Project {
		out = append(out, "project "+after.Project)
	}
	if before.Branch != after.Branch {
		if after.Branch == "" {
			out = append(out, "the checked out branch")
		} else {
			out = append(out, "branch "+after.Branch)
		}
	}
	if before.Spec != after.Spec {
		out = append(out, "schedule "+after.Spec)
	}
	if before.Timezone != after.Timezone {
		out = append(out, "zone "+after.Timezone)
	}
	if before.Once != after.Once {
		if after.Once {
			out = append(out, "once")
		} else {
			out = append(out, "no longer once")
		}
	}
	if !before.ExpiresAt.Equal(after.ExpiresAt) {
		if after.ExpiresAt.IsZero() {
			out = append(out, "no expiry")
		} else {
			out = append(out, "until "+after.ExpiresAt.In(time.Local).Format("2006-01-02 15:04"))
		}
	}
	if before.BatchSeconds != after.BatchSeconds {
		out = append(out, fmt.Sprintf("batch %ds", after.BatchSeconds))
	}
	out = append(out, conditionChanges(before.Condition, after.Condition)...)
	if copied != "" {
		out = append(out, copied)
	}
	return strings.Join(out, ", ")
}

func conditionChanges(before, after *Condition) (out []string) {
	if before.same(after) {
		return nil
	}
	if after == nil {
		return []string{"no condition"}
	}
	var was Condition
	if before != nil {
		was = *before
	}
	if was.Script != after.Script || was.Question != after.Question {
		out = append(out, "condition "+ConditionName(after.Kind()))
	}
	if after.Kind() != ConditionAI {
		return out
	}
	if was.Model != after.Model {
		out = append(out, "condition model "+firstOf(after.Model, "same as task"))
	}
	if was.Effort != after.Effort {
		unset := "same as task"
		if after.Model != "" {
			unset = "default (CLI)"
		}
		out = append(out, "condition effort "+firstOf(after.Effort, unset))
	}
	return out
}
