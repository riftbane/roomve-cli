package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

func (a *app) taskCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "task",
		Aliases: []string{"tasks", "t"},
		Short:   "Tasks of a project (kept in sync with their GitHub issues)",
	}
	c.AddCommand(a.taskListCmd(), a.taskViewCmd(), a.taskCreateCmd(), a.taskEditCmd(), a.taskCommentCmd(),
		a.taskStateCmd("close", "done", "Mark a task done (closes its GitHub issue)"),
		a.taskStateCmd("cancel", "cancelled", "Mark a task cancelled (closes its issue as not planned)"),
		a.taskStateCmd("reopen", "todo", "Put a task back to do (reopens its issue)"),
		a.taskStateCmd("start", "doing", "Mark a task in progress"),
		a.taskDeleteCmd(), a.taskIssueCmd())
	return c
}

func taskID(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(s, "#"))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%q is not a task id (a number, as `wr task list` shows)", s)
	}
	return n, nil
}

func (a *app) taskListCmd() *cobra.Command {
	var status, assignee, epic, label, search string
	c := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the tasks and the epics of a project",
		Example: "  wr task list\n  wr task list --assignee me --status all\n  wr task list --search \"#22\"",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_tasks", map[string]any{"project": p, "status": status, "assignee": assignee,
				"epic": epic, "label": label, "search": search})
		},
	}
	addProjectFlag(c)
	c.Flags().StringVarP(&status, "status", "s", "open", "open, todo, doing, done, cancelled or all")
	c.Flags().StringVarP(&assignee, "assignee", "a", "", "username, name, me, or none")
	c.Flags().StringVarP(&epic, "epic", "e", "", "epic id or title, or none")
	c.Flags().StringVarP(&label, "label", "l", "", "only the tasks with this label")
	c.Flags().StringVarP(&search, "search", "S", "", "words of the title or description, or an issue like #512")
	return c
}

func (a *app) taskViewCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "view <id>",
		Aliases: []string{"show", "read"},
		Short:   "Show a task with its description and comments",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := taskID(args[0])
			if err != nil {
				return err
			}
			return a.show(cmd, "task_read", map[string]any{"project": p, "task_id": id})
		},
	}
	addProjectFlag(c)
	return c
}

func addTaskFields(c *cobra.Command) {
	c.Flags().StringP("title", "t", "", "title, one line")
	c.Flags().StringP("body", "b", "", "description in Markdown")
	c.Flags().StringP("body-file", "F", "", "read the description from a file (- for standard input)")
	c.Flags().StringP("assignee", "a", "", "username, name or me")
	c.Flags().String("due", "", "due day, YYYY-MM-DD")
	c.Flags().StringP("epic", "e", "", "epic id or exact title")
	c.Flags().StringSliceP("label", "l", nil, "label (repeat it, or separate with commas)")
}

func (a *app) taskCreateCmd() *cobra.Command {
	var status, issueRepo string
	var editor bool
	c := &cobra.Command{
		Use:     "create",
		Aliases: []string{"new", "add"},
		Short:   "Create a task",
		Example: "  wr task create -t \"Fix the camera\" -l bug -a me\n" +
			"  wr task create -t \"Alpha plan\" -F plan.md --issue-repo vespera-online",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			title, _ := cmd.Flags().GetString("title")
			if strings.TrimSpace(title) == "" {
				return errors.New("a task needs a title: --title")
			}
			body, _, err := a.readText(cmd, "body", "body-file")
			if err != nil {
				return err
			}
			if editor {
				if body, err = editText(body, "task.md"); err != nil {
					return err
				}
			}
			args2 := map[string]any{"project": p, "title": title, "description": body, "status": status,
				"issue_repo": issueRepo}
			for flag, key := range map[string]string{"assignee": "assignee", "due": "due_date", "epic": "epic"} {
				if v, _ := cmd.Flags().GetString(flag); v != "" {
					args2[key] = v
				}
			}
			if labels, _ := cmd.Flags().GetStringSlice("label"); len(labels) > 0 {
				args2["labels"] = labels
			}
			return a.show(cmd, "task_create", args2)
		},
	}
	addProjectFlag(c)
	addTaskFields(c)
	c.Flags().StringVarP(&status, "status", "s", "todo", "todo, doing, done or cancelled")
	c.Flags().StringVar(&issueRepo, "issue-repo", "", "also open its GitHub issue in this repo of the project")
	c.Flags().BoolVarP(&editor, "editor", "E", false, "write the description in your editor ($EDITOR)")
	return c
}

var descriptionRE = regexp.MustCompile(`(?s)\nDescription:\n(.*?)\n\n(?:Comments \(\d+\):|No comments\.)`)
var titleLineRE = regexp.MustCompile(`^([^\n]*)\nid \d+ · `)

// currentTask reads the title and the description of a task, to send them as the base of a change: if someone
// changed them in the meantime, nothing is written.
func (a *app) currentTask(cmd *cobra.Command, p string, id int) (title, body string, err error) {
	r, err := a.client.CallTool(cmd.Context(), "task_read", map[string]any{"project": p, "task_id": id}, nil)
	if err != nil {
		return "", "", err
	}
	if r.IsError {
		return "", "", errors.New(strings.TrimSpace(r.Text()))
	}
	text := r.Text()
	if m := titleLineRE.FindStringSubmatch(text); m != nil {
		title = m[1]
	}
	if m := descriptionRE.FindStringSubmatch(text); m != nil && m[1] != "(empty)" {
		body = m[1]
	}
	return title, body, nil
}

func (a *app) taskEditCmd() *cobra.Command {
	var status string
	var editor, noLabels bool
	c := &cobra.Command{
		Use:     "edit <id>",
		Aliases: []string{"update"},
		Short:   "Change a task",
		Long: `Change a task. Only the fields you pass change. --body replaces the whole description; --editor opens
the current description in your editor. If someone changed the title or the description in the meantime (on
Workspace or on GitHub), nothing is written and you see both versions.`,
		Example: "  wr task edit 104 --status doing\n  wr task edit 104 -E\n  wr task edit 104 --due \"\"   # remove the due day",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := taskID(args[0])
			if err != nil {
				return err
			}
			upd := map[string]any{"project": p, "task_id": id}
			body, hasBody, err := a.readText(cmd, "body", "body-file")
			if err != nil {
				return err
			}
			titleChanged := cmd.Flags().Changed("title")
			if hasBody || editor || titleChanged {
				oldTitle, oldBody, err := a.currentTask(cmd, p, id)
				if err != nil {
					return err
				}
				if editor {
					start := oldBody
					if hasBody {
						start = body
					}
					if body, err = editText(start, fmt.Sprintf("task-%d.md", id)); err != nil {
						return err
					}
					hasBody = body != oldBody
				}
				if hasBody {
					upd["description"] = body
					upd["base_description"] = oldBody
				}
				if titleChanged {
					upd["title"], _ = cmd.Flags().GetString("title")
					if oldTitle != "" {
						upd["base_title"] = oldTitle
					}
				}
			}
			if status != "" {
				upd["status"] = status
			}
			for flag, key := range map[string]string{"assignee": "assignee", "due": "due_date", "epic": "epic"} {
				if cmd.Flags().Changed(flag) {
					upd[key], _ = cmd.Flags().GetString(flag)
				}
			}
			if cmd.Flags().Changed("label") {
				upd["labels"], _ = cmd.Flags().GetStringSlice("label")
			}
			if noLabels {
				upd["labels"] = []string{}
			}
			if len(upd) == 2 {
				return errors.New("nothing to change: pass --title, --body, --status, --assignee, --due, --epic or --label")
			}
			return a.show(cmd, "task_update", upd)
		},
	}
	addProjectFlag(c)
	addTaskFields(c)
	c.Flags().StringVarP(&status, "status", "s", "", "todo, doing, done or cancelled")
	c.Flags().BoolVarP(&editor, "editor", "E", false, "edit the description in your editor ($EDITOR)")
	c.Flags().BoolVar(&noLabels, "no-labels", false, "remove all the labels")
	c.Flags().Lookup("label").Usage = "the labels it must have (replaces the current ones)"
	return c
}

func (a *app) taskStateCmd(name, status, short string) *cobra.Command {
	c := &cobra.Command{
		Use:   name + " <id>...",
		Short: short,
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			for _, s := range args {
				id, err := taskID(s)
				if err != nil {
					return err
				}
				if err := a.show(cmd, "task_update", map[string]any{"project": p, "task_id": id, "status": status}); err != nil {
					return err
				}
			}
			return nil
		},
	}
	addProjectFlag(c)
	return c
}

func (a *app) taskCommentCmd() *cobra.Command {
	var editor bool
	c := &cobra.Command{
		Use:     "comment <id>",
		Short:   "Comment on a task (@username reaches that person's inbox)",
		Example: "  wr task comment 104 -b \"Done in #23\"\n  git log -1 --format=%B | wr task comment 104 -F -",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := taskID(args[0])
			if err != nil {
				return err
			}
			body, _, err := a.readText(cmd, "body", "body-file")
			if err != nil {
				return err
			}
			if editor {
				if body, err = editText(body, "comment.md"); err != nil {
					return err
				}
			}
			if strings.TrimSpace(body) == "" {
				return errors.New("the comment is empty: --body, --body-file or --editor")
			}
			return a.show(cmd, "task_comment", map[string]any{"project": p, "task_id": id, "body": body})
		},
	}
	addProjectFlag(c)
	c.Flags().StringP("body", "b", "", "the comment in Markdown")
	c.Flags().StringP("body-file", "F", "", "read the comment from a file (- for standard input)")
	c.Flags().BoolVarP(&editor, "editor", "E", false, "write it in your editor ($EDITOR)")
	return c
}

func (a *app) taskDeleteCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a task (one with a GitHub issue can only be cancelled)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := taskID(args[0])
			if err != nil {
				return err
			}
			if err := a.confirm(cmd, fmt.Sprintf("Delete task %d of %s?", id, p)); err != nil {
				return err
			}
			return a.show(cmd, "task_delete", map[string]any{"project": p, "task_id": id})
		},
	}
	addProjectFlag(c)
	addYesFlag(c)
	return c
}

func (a *app) taskIssueCmd() *cobra.Command {
	c := &cobra.Command{Use: "issue", Short: "The GitHub issue of a task"}
	open := &cobra.Command{
		Use:   "open <task-id> [<repo>]",
		Short: "Open the GitHub issue of a task (as you; needs GitHub connected in Workspace)",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := taskID(args[0])
			if err != nil {
				return err
			}
			return a.show(cmd, "task_issue_create", map[string]any{"project": p, "task_id": id, "repo": secondArg(args)})
		},
	}
	link := &cobra.Command{
		Use:   "link <task-id> <issue>",
		Short: "Link an existing issue (owner/repo#N or #N): the task takes its title, description and state",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := taskID(args[0])
			if err != nil {
				return err
			}
			if err := a.confirm(cmd, fmt.Sprintf("Replace title, description and state of task %d with those of %s?", id, args[1])); err != nil {
				return err
			}
			return a.show(cmd, "task_issue_link", map[string]any{"project": p, "task_id": id, "issue": args[1], "overwrite": true})
		},
	}
	from := &cobra.Command{
		Use:   "import <issue>",
		Short: "Make the task of an issue that has none",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "task_from_issue", map[string]any{"project": p, "issue": args[0]})
		},
	}
	var state string
	orphans := &cobra.Command{
		Use:   "orphans [<words or number>]",
		Short: "Issues of the project's repos that have no task",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "github_orphans", map[string]any{"project": p, "query": firstArg(args), "state": state})
		},
	}
	orphans.Flags().StringVar(&state, "state", "open", "open, closed or all")
	search := &cobra.Command{
		Use:   "search <words or number>",
		Short: "Search the issues and pull requests of the project's repos",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "github_search", map[string]any{"project": p, "query": args[0]})
		},
	}
	for _, s := range []*cobra.Command{open, link, from, orphans, search} {
		addProjectFlag(s)
		c.AddCommand(s)
	}
	addYesFlag(link)
	return c
}

func secondArg(args []string) string {
	if len(args) > 1 {
		return args[1]
	}
	return ""
}

// editText opens text in $VISUAL/$EDITOR and returns what was saved.
func editText(text, name string) (string, error) {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
		if _, err := exec.LookPath("nano"); err == nil {
			ed = "nano"
		}
		if isWindows() {
			ed = "notepad"
		}
	}
	f, err := os.CreateTemp("", "wr-*-"+name)
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	parts := strings.Fields(ed)
	cmd := exec.Command(parts[0], append(parts[1:], f.Name())...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor %s: %w", ed, err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(data), "\n"), nil
}
