package cli

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/marein/dev-cockpit/internal/project"
	"github.com/spf13/cobra"
)

const (
	settingsTagsPath       = "/settings/projects/tags"
	settingsTagsNewPath    = settingsTagsPath + "/new"
	settingsTagsEditPath   = settingsTagsPath + "/edit"
	settingsTagsDeletePath = settingsTagsPath + "/delete"
	settingsTagsMergePath  = settingsTagsPath + "/merge"
)

func newProjectTagSetCommand(opts *inspectOptions) *cobra.Command {
	var add, remove []string
	var clear bool
	cmd := &cobra.Command{
		Use:   "project-tag-set <project> [<tag>...]",
		Short: "Set or update the tags of a main project",
		Long: "Set or update the tags of a main project. Pass tag names as arguments to replace " +
			"the project's whole tag list, `--clear` to remove every tag from it, or `--add` and " +
			"`--remove` (either or both, repeatable) to update its existing tags without touching " +
			"the rest. Existing tags are matched case insensitively and keep their spelling and " +
			"color; unknown tags are created with the next free color. Removing a tag from a " +
			"project leaves the tag itself in place. A linked git worktree carries no tags and is " +
			"refused, tag its main project instead.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectTagSet(cmd.OutOrStdout(), *opts, args[0], args[1:], add, remove, clear)
		},
	}
	cmd.Flags().StringArrayVar(&add, "add", nil, "add a tag to the project while keeping its other tags, repeatable")
	cmd.Flags().StringArrayVar(&remove, "remove", nil, "remove a tag from the project while keeping its other tags, repeatable")
	cmd.Flags().BoolVar(&clear, "clear", false, "remove every tag from the project")
	return cmd
}

func runProjectTagSet(out io.Writer, opts inspectOptions, target string, tags, add, remove []string, clear bool) error {
	hasPositional := len(tags) > 0
	hasPatch := len(add) > 0 || len(remove) > 0
	switch {
	case clear && (hasPositional || hasPatch):
		return errors.New("give tag names to replace, --clear, or --add and --remove, not together")
	case hasPositional && hasPatch:
		return errors.New("give tag names to replace, or --add and --remove, not both")
	case !clear && !hasPositional && !hasPatch:
		return errors.New("give tag names to set, --add or --remove to update, or --clear to remove every tag")
	}
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	payload := map[string]any{}
	switch {
	case clear:
		payload["clear"] = true
	case hasPositional:
		payload["tags"] = tags
	default:
		if len(add) > 0 {
			payload["add"] = add
		}
		if len(remove) > 0 {
			payload["remove"] = remove
		}
	}
	path := "/projects/" + url.PathEscape(strings.TrimSpace(target)) + "/tags/set"
	answer, err := client.PostJSON(path, payload, actionTimeout)
	if err != nil {
		return err
	}
	name := plaintext.Visible(text(answer["project"]))
	items, _ := answer["tags"].([]any)
	if len(items) == 0 {
		fmt.Fprintf(out, "%s has no tags\n", name)
		return nil
	}
	fmt.Fprintf(out, "tags of %s: %s\n", name, formatTagSummary(items))
	return nil
}

func newProjectTagListCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "project-tag-list",
		Short: "List every project tag with its color and projects",
		Long: "List every project tag in alphabetical order with its color and the main projects " +
			"carrying it, or none when no project carries it. Reads only, changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runProjectTagList(cmd.OutOrStdout(), *opts)
		},
	}
}

func runProjectTagList(out io.Writer, opts inspectOptions) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.GetJSON(settingsTagsPath, actionTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, formatTagList(answer))
	return err
}

func formatTagList(answer map[string]any) string {
	raw, _ := answer["tags"].([]any)
	var b strings.Builder
	fmt.Fprintf(&b, "Tags (%d)\n", len(raw))
	if len(raw) == 0 {
		b.WriteString("  none\n")
		return b.String()
	}
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		name := plaintext.Visible(text(m["name"]))
		color := plaintext.Visible(text(m["color"]))
		projects := formatStringList(m["projects"])
		if projects == "" {
			projects = "none"
		}
		fmt.Fprintf(&b, "  %s (%s)  %s\n", name, color, projects)
	}
	return b.String()
}

func newProjectTagNewCommand(opts *inspectOptions) *cobra.Command {
	var color string
	cmd := &cobra.Command{
		Use:   "project-tag-new <name>",
		Short: "Create a project tag",
		Long: "Create a project tag on its own, without needing a project. Without `--color` it " +
			"takes the next free color from the tag palette (" + strings.Join(project.TagColors, ", ") + "). " +
			"Names may hold only A to Z, a to z, 0 to 9, - and _, up to 40 characters, and must " +
			"not already exist in any case.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("color") && strings.TrimSpace(color) == "" {
				return errors.New(`A tag cannot wear "", it is none of the tag colors.`)
			}
			return runProjectTagNew(cmd.OutOrStdout(), *opts, args[0], color)
		},
	}
	cmd.Flags().StringVar(&color, "color", "", "color from the tag palette: "+strings.Join(project.TagColors, ", ")+" (default: next free color)")
	return cmd
}

func runProjectTagNew(out io.Writer, opts inspectOptions, name, color string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	payload := map[string]any{"name": name}
	if color != "" {
		payload["color"] = color
	}
	answer, err := client.PostJSON(settingsTagsNewPath, payload, actionTimeout)
	if err != nil {
		return err
	}
	tag, _ := answer["tag"].(map[string]any)
	fmt.Fprintf(out, "tag %s created (%s)\n", plaintext.Visible(text(tag["name"])), plaintext.Visible(text(tag["color"])))
	return nil
}

func newProjectTagEditCommand(opts *inspectOptions) *cobra.Command {
	var name, color string
	cmd := &cobra.Command{
		Use:   "project-tag-edit <tag>",
		Short: "Rename or recolor an existing project tag",
		Long: "Rename or recolor an existing project tag, matched case insensitively, across " +
			"every project carrying it. Only the flags you pass change anything. Changing only " +
			"the casing of the same tag works, while renaming onto another existing tag is " +
			"refused: use `project-tag-merge` to merge two tags.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var namePtr, colorPtr *string
			if cmd.Flags().Changed("name") {
				v := name
				namePtr = &v
			}
			if cmd.Flags().Changed("color") {
				v := color
				colorPtr = &v
			}
			return runProjectTagEdit(cmd.OutOrStdout(), *opts, args[0], namePtr, colorPtr)
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "new name for the tag")
	cmd.Flags().StringVar(&color, "color", "", "new color from the tag palette: "+strings.Join(project.TagColors, ", "))
	return cmd
}

func runProjectTagEdit(out io.Writer, opts inspectOptions, target string, name, color *string) error {
	if name == nil && color == nil {
		return errors.New("give --name, --color, or both")
	}
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	payload := map[string]any{"tag": target}
	if name != nil {
		payload["name"] = *name
	}
	if color != nil {
		payload["color"] = *color
	}
	answer, err := client.PostJSON(settingsTagsEditPath, payload, actionTimeout)
	if err != nil {
		return err
	}
	before, _ := answer["before"].(map[string]any)
	after, _ := answer["tag"].(map[string]any)
	afterName := plaintext.Visible(text(after["name"]))
	afterColor := plaintext.Visible(text(after["color"]))
	if !jsonBool(answer["changed"]) {
		fmt.Fprintf(out, "tag %s (%s) unchanged\n", afterName, afterColor)
		return nil
	}
	beforeName := plaintext.Visible(text(before["name"]))
	beforeColor := plaintext.Visible(text(before["color"]))
	switch {
	case beforeName != afterName && beforeColor != afterColor:
		fmt.Fprintf(out, "tag %s renamed to %s and recolored to %s\n", beforeName, afterName, afterColor)
	case beforeName != afterName:
		fmt.Fprintf(out, "tag %s renamed to %s (%s)\n", beforeName, afterName, afterColor)
	default:
		fmt.Fprintf(out, "tag %s recolored from %s to %s\n", afterName, beforeColor, afterColor)
	}
	return nil
}

func newProjectTagDeleteCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "project-tag-delete <tag>...",
		Short: "Delete project tags for good, once the user approves",
		Long: "Delete one or more project tags, matched case insensitively, removing each " +
			"from every project carrying it. There is no undo, so only run this when the user " +
			"asked for it. The delete asks the user first: the answer says `waits for the user's " +
			"approval` at once and never waits for the decision, and the tags are deleted when " +
			"they approve. When they deny it, let half an hour pass or the cockpit restarts while " +
			"it waits, the tags stay. Either way a note lands in your thread with the outcome; do " +
			"not wait, sleep or poll for it, and do not run the delete again while it waits, a " +
			"second one is refused. The user can turn the question off for every assistant and global trigger, when " +
			"approving or with the Tag delete approval under Settings › Approvals; " +
			"you cannot. With the question off the delete runs at once and prints what it deleted." + deleteManyHelp("tags"),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDeleteMany(cmd.OutOrStdout(), *opts, settingsTagsDeletePath, "tag", args)
		},
	}
}

func newProjectTagMergeCommand(opts *inspectOptions) *cobra.Command {
	var into string
	cmd := &cobra.Command{
		Use:   "project-tag-merge <from>... --into <into>",
		Short: "Merge project tags into one target tag, once the user approves",
		Long: "Merge one or more source tags into an existing target tag, matched case " +
			"insensitively. Pass `project-tag-merge <from> <into>` for one source tag or " +
			"`project-tag-merge <from>... --into <into>` for one or more. Every project carrying a source " +
			"tag gets the target tag once, the target keeps its name and color, and the source " +
			"tags are removed. There is no undo. The merge asks the user first: the answer says " +
			"`waits for the user's approval` at once and never waits for the decision, and the " +
			"tags are merged when they approve. When they deny it, let half an hour pass or the " +
			"cockpit restarts while it waits, the tags stay separate. Either way a note lands in " +
			"your thread with the outcome; do not wait, sleep or poll for it, and do not run the " +
			"merge again while it waits, a second one is refused. The user can turn the question " +
			"off for every assistant and global trigger, when approving or with the Tag merge approval under " +
			"Settings › Approvals; you cannot. With the question off the merge runs " +
			"at once and prints what it merged.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			sources, target, err := parseTagMergeArgs(args, into, cmd.Flags().Changed("into"))
			if err != nil {
				return err
			}
			return runProjectTagMerge(cmd.OutOrStdout(), *opts, sources, target)
		},
	}
	cmd.Flags().StringVar(&into, "into", "", "target tag that stays and keeps its name and color")
	return cmd
}

func parseTagMergeArgs(args []string, into string, intoChanged bool) ([]string, string, error) {
	if intoChanged {
		target := strings.TrimSpace(into)
		if target == "" {
			return nil, "", errors.New("give the target tag with --into")
		}
		if len(args) == 0 {
			return nil, "", errors.New("name at least one source tag to merge")
		}
		return args, target, nil
	}
	switch len(args) {
	case 2:
		return []string{args[0]}, args[1], nil
	case 1:
		return nil, "", errors.New("give source and target tags: project-tag-merge <from> <into> or project-tag-merge <from>... --into <into>")
	default:
		return nil, "", errors.New("pass --into <target> when merging several tags")
	}
}

func runProjectTagMerge(out io.Writer, opts inspectOptions, sources []string, into string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.PostJSON(settingsTagsMergePath, map[string]any{"from": sources, "into": into}, actionTimeout)
	if err != nil {
		return err
	}
	if jsonBool(answer["pending"]) {
		_, err = io.WriteString(out, approvalLine(answer))
		return err
	}
	fmt.Fprintln(out, plaintext.Visible(text(answer["merged"])))
	return nil
}

func formatTagSummary(raw []any) string {
	parts := make([]string, 0, len(raw))
	for _, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s (%s)", plaintext.Visible(text(m["name"])), plaintext.Visible(text(m["color"]))))
	}
	return strings.Join(parts, ", ")
}

func formatStringList(raw any) string {
	items, _ := raw.([]any)
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok && s != "" {
			parts = append(parts, plaintext.Visible(s))
		}
	}
	return strings.Join(parts, ", ")
}
