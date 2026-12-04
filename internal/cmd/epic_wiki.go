package cmd

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

func (a *app) epicCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "epic",
		Aliases: []string{"epics", "roadmap"},
		Short:   "Epics of the roadmap",
	}
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the epics (with their progress)",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			r, err := a.call(cmd, "project_tasks", map[string]any{"project": p})
			if err != nil {
				return err
			}
			if a.jsonOut {
				return a.print(r)
			}
			text := r.Text()
			if i := strings.Index(text, "\nEpics"); i >= 0 {
				text = text[i+1:]
				if j := strings.Index(text, "\n\nLabels:"); j >= 0 {
					text = text[:j]
				}
			} else {
				text = "No epics."
			}
			fmt.Fprintln(a.out, strings.TrimSpace(text))
			return nil
		},
	}
	view := &cobra.Command{
		Use:   "view <epic>",
		Short: "Show an epic (id or exact title) with its tasks",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_tasks", map[string]any{"project": p, "status": "all", "epic": args[0]})
		},
	}
	create := &cobra.Command{
		Use:     "create",
		Short:   "Create an epic",
		Example: "  wr epic create -t \"Crafting\" --start 2026-12-01 --due 2026-12-20",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			e, err := a.epicFields(cmd)
			if err != nil {
				return err
			}
			if s, _ := e["title"].(string); strings.TrimSpace(s) == "" {
				return errors.New("an epic needs a title: --title")
			}
			e["project"] = p
			return a.show(cmd, "epic_create", e)
		},
	}
	edit := &cobra.Command{
		Use:   "edit <epic-id>",
		Short: "Change an epic (only the fields you pass)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("%q is not an epic id", args[0])
			}
			e, err := a.epicFields(cmd)
			if err != nil {
				return err
			}
			if len(e) == 0 {
				return errors.New("nothing to change")
			}
			e["project"], e["epic_id"] = p, id
			return a.show(cmd, "epic_update", e)
		},
	}
	del := &cobra.Command{
		Use:   "delete <epic-id>",
		Short: "Delete an epic (its tasks stay, outside any epic)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("%q is not an epic id", args[0])
			}
			if err := a.confirm(cmd, fmt.Sprintf("Delete epic %d of %s?", id, p)); err != nil {
				return err
			}
			return a.show(cmd, "epic_delete", map[string]any{"project": p, "epic_id": id})
		},
	}
	for _, s := range []*cobra.Command{create, edit} {
		s.Flags().StringP("title", "t", "", "title")
		s.Flags().StringP("body", "b", "", "description in Markdown")
		s.Flags().StringP("body-file", "F", "", "read the description from a file (- for standard input)")
		s.Flags().String("color", "", "hex colour, e.g. #4f8cff")
		s.Flags().String("start", "", "first day, YYYY-MM-DD")
		s.Flags().String("due", "", "last day, YYYY-MM-DD")
	}
	addYesFlag(del)
	for _, s := range []*cobra.Command{list, view, create, edit, del} {
		addProjectFlag(s)
		c.AddCommand(s)
	}
	return c
}

func (a *app) epicFields(cmd *cobra.Command) (map[string]any, error) {
	e := map[string]any{}
	for flag, key := range map[string]string{"title": "title", "color": "color", "start": "start_date", "due": "due_date"} {
		if cmd.Flags().Changed(flag) {
			e[key], _ = cmd.Flags().GetString(flag)
		}
	}
	body, ok, err := a.readText(cmd, "body", "body-file")
	if err != nil {
		return nil, err
	}
	if ok {
		e["description"] = body
	}
	return e, nil
}

// --- wiki -----------------------------------------------------------------------------------------------------------

var (
	wikiVersionRE = regexp.MustCompile(`(?m)^page id \d+ · version (\d+) ·`)
	wikiTextRE    = regexp.MustCompile(`(?s)\n\nText:\n(.*?)(?:\n\nImages \(keep|\z)`)
)

func (a *app) wikiCmd() *cobra.Command {
	c := &cobra.Command{Use: "wiki", Short: "The wiki of a project"}
	list := &cobra.Command{
		Use:     "list [<words>]",
		Aliases: []string{"ls", "search"},
		Short:   "The tree of the pages, or the pages that contain some words",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "wiki_pages", map[string]any{"project": p, "search": firstArg(args)})
		},
	}
	view := &cobra.Command{
		Use:     "view <page-id>",
		Aliases: []string{"read", "show"},
		Short:   "Show a page in Markdown",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := pageID(args[0])
			if err != nil {
				return err
			}
			return a.show(cmd, "wiki_read", map[string]any{"project": p, "page_id": id})
		},
	}
	var parent string
	var editor bool
	create := &cobra.Command{
		Use:     "create",
		Short:   "Create a page",
		Example: "  wr wiki create -t \"The city of Vespera\" -F city.md --parent World",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			title, _ := cmd.Flags().GetString("title")
			if strings.TrimSpace(title) == "" {
				return errors.New("a page needs a title: --title")
			}
			text, _, err := a.readText(cmd, "body", "body-file")
			if err != nil {
				return err
			}
			if editor {
				if text, err = editText(text, "page.md"); err != nil {
					return err
				}
			}
			return a.show(cmd, "wiki_create", map[string]any{"project": p, "title": title, "text": text, "parent": parent})
		},
	}
	create.Flags().StringVar(&parent, "parent", "", "the page it goes under (id or exact title)")
	var removeImages bool
	var move string
	edit := &cobra.Command{
		Use:   "edit <page-id>",
		Short: "Change a page: its title, its whole text, or its place",
		Long: `Change a page. --body/--body-file replace the WHOLE text; --editor opens the current text in your editor.
Keep the {{image …}} lines where the images go (or pass --remove-images). If someone changed the page in the
meantime, nothing is written.`,
		Example: "  wr wiki edit 12 -E\n  wr wiki edit 12 -F page.md\n  wr wiki edit 12 --move \"\"   # to the top",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := pageID(args[0])
			if err != nil {
				return err
			}
			upd := map[string]any{"project": p, "page_id": id}
			text, hasText, err := a.readText(cmd, "body", "body-file")
			if err != nil {
				return err
			}
			titleChanged := cmd.Flags().Changed("title")
			if hasText || editor || titleChanged {
				r, err := a.call(cmd, "wiki_read", map[string]any{"project": p, "page_id": id})
				if err != nil {
					return err
				}
				cur := r.Text()
				m := wikiVersionRE.FindStringSubmatch(cur)
				if m == nil {
					return errors.New("cannot read the version of the page")
				}
				upd["version"], _ = strconv.Atoi(m[1])
				if editor {
					old := ""
					if t := wikiTextRE.FindStringSubmatch(cur); t != nil && t[1] != "(empty)" {
						old = t[1]
					}
					if strings.Contains(cur, "[cut: the page is longer") {
						return errors.New("the page is too long to edit here: use the website")
					}
					start := old
					if hasText {
						start = text
					}
					if text, err = editText(start, fmt.Sprintf("page-%d.md", id)); err != nil {
						return err
					}
					hasText = text != old
				}
				if hasText {
					upd["text"] = text
				}
				if titleChanged {
					upd["title"], _ = cmd.Flags().GetString("title")
				}
			}
			if removeImages {
				upd["remove_images"] = true
			}
			if cmd.Flags().Changed("move") {
				upd["parent"] = move
			}
			if cmd.Flags().Changed("position") {
				upd["position"], _ = cmd.Flags().GetInt("position")
			}
			if len(upd) <= 3 && upd["text"] == nil && upd["title"] == nil && upd["parent"] == nil && upd["position"] == nil {
				return errors.New("nothing to change")
			}
			return a.show(cmd, "wiki_update", upd)
		},
	}
	edit.Flags().BoolVar(&removeImages, "remove-images", false, "allow the new text to leave out images of the page")
	edit.Flags().StringVar(&move, "move", "", "move it under this page (id or title); \"\" for the top")
	edit.Flags().Int("position", 0, "its place among its siblings, from 0")
	for _, s := range []*cobra.Command{create, edit} {
		s.Flags().StringP("title", "t", "", "title")
		s.Flags().StringP("body", "b", "", "the text in Markdown")
		s.Flags().StringP("body-file", "F", "", "read the text from a file (- for standard input)")
		s.Flags().BoolVarP(&editor, "editor", "E", false, "write the text in your editor ($EDITOR)")
	}
	del := &cobra.Command{
		Use:   "delete <page-id>",
		Short: "Delete a page",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			id, err := pageID(args[0])
			if err != nil {
				return err
			}
			if err := a.confirm(cmd, fmt.Sprintf("Delete wiki page %d of %s?", id, p)); err != nil {
				return err
			}
			return a.show(cmd, "wiki_delete", map[string]any{"project": p, "page_id": id})
		},
	}
	addYesFlag(del)
	status := &cobra.Command{
		Use:   "publication",
		Short: "Is the wiki published on the web, where, with which copies",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "wiki_publication", map[string]any{"project": p})
		},
	}
	var visibility string
	publish := &cobra.Command{
		Use:   "publish",
		Short: "Put a new copy of the wiki online now",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "wiki_publish", map[string]any{"project": p, "action": "publish", "visibility": visibility})
		},
	}
	publish.Flags().StringVar(&visibility, "visibility", "", "public (everyone) or link (only with the secret address)")
	unpublish := &cobra.Command{
		Use:   "unpublish",
		Short: "Take the published wiki offline (its copies stay)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			if err := a.confirm(cmd, "Take the wiki of "+p+" offline?"); err != nil {
				return err
			}
			return a.show(cmd, "wiki_publish", map[string]any{"project": p, "action": "unpublish"})
		},
	}
	addYesFlag(unpublish)
	for _, s := range []*cobra.Command{list, view, create, edit, del, status, publish, unpublish} {
		addProjectFlag(s)
		c.AddCommand(s)
	}
	return c
}

func pageID(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%q is not a page id (a number, as `wr wiki list` shows)", s)
	}
	return n, nil
}
