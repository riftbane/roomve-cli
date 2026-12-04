package cmd

import (
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

func (a *app) projectCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "project",
		Aliases: []string{"projects", "p"},
		Short:   "Projects and their shared folders",
	}
	c.AddCommand(
		&cobra.Command{
			Use:     "list",
			Aliases: []string{"ls"},
			Short:   "The projects you can work on, with their repos",
			Args:    cobra.NoArgs,
			RunE:    func(cmd *cobra.Command, args []string) error { return a.show(cmd, "list_projects", nil) },
		},
		a.projectUseCmd(),
		a.projectFilesCmd(),
		a.projectReadCmd(),
		a.projectWriteCmd(),
		a.projectUploadCmd(),
		a.projectDownloadCmd(),
		a.projectMoveCmd(),
		a.projectRenameCmd(),
		a.projectRemoveCmd(),
		a.projectPullCmd(),
		a.projectPushCmd(),
	)
	return c
}

func (a *app) projectUseCmd() *cobra.Command {
	var clear bool
	return func() *cobra.Command {
		c := &cobra.Command{
			Use:   "use [<project>]",
			Short: "Set the default project of the other commands",
			Long: `Set the project used when a command gets no --project. Without arguments, show it.
ROOMVE_PROJECT in the environment wins over it.`,
			Example: "  wr project use Vespera\n  wr project use --clear",
			Args:    cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if clear {
					a.cfg.Project = ""
					return a.cfg.Save()
				}
				if len(args) == 0 {
					if a.cfg.Project == "" {
						return errors.New("no default project: `wr project use <name>`")
					}
					fmt.Fprintln(a.out, a.cfg.Project)
					return nil
				}
				// Check that it exists and that it can be opened.
				if _, err := a.call(cmd, "project_files", map[string]any{"project": args[0]}); err != nil {
					return err
				}
				a.cfg.Project = args[0]
				if err := a.cfg.Save(); err != nil {
					return err
				}
				fmt.Fprintf(a.errOut, "✓ Default project: %s\n", args[0])
				return nil
			},
		}
		c.Flags().BoolVar(&clear, "clear", false, "remove the default project")
		return c
	}()
}

func (a *app) projectFilesCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "files [<folder>]",
		Aliases: []string{"ls"},
		Short:   "List a folder of the project's shared folder",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_files", map[string]any{"project": p, "path": firstArg(args)})
		},
	}
	addProjectFlag(c)
	return c
}

func (a *app) projectReadCmd() *cobra.Command {
	var max int
	c := &cobra.Command{
		Use:     "read <path>",
		Aliases: []string{"cat"},
		Short:   "Show a text file of the project (for any file, use download)",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_read", map[string]any{"project": p, "path": args[0], "max_chars": max})
		},
	}
	addProjectFlag(c)
	c.Flags().IntVar(&max, "max-chars", 30000, "longest text shown (200–200000)")
	return c
}

func (a *app) projectWriteCmd() *cobra.Command {
	var replace bool
	c := &cobra.Command{
		Use:   "write <path>",
		Short: "Save a text file in the project",
		Long: `Save a text file in the project's shared folder, with the text of --file, or of standard input.
An existing file is kept and the new one gets a number, unless --replace (the old one goes to the trash).`,
		Example: "  wr project write Documents/notes.md --file notes.md\n  echo hello | wr project write hello.txt",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			text, ok, err := a.readText(cmd, "text", "file")
			if err != nil {
				return err
			}
			if !ok {
				data, err := io.ReadAll(a.in)
				if err != nil {
					return err
				}
				text = string(data)
			}
			return a.show(cmd, "project_write", map[string]any{"project": p, "path": args[0], "content": text, "replace": replace})
		},
	}
	addProjectFlag(c)
	c.Flags().StringP("file", "f", "", "read the text from this file (- for standard input)")
	c.Flags().String("text", "", "the text itself")
	c.Flags().BoolVar(&replace, "replace", false, "replace a file with the same name")
	return c
}

func (a *app) projectUploadCmd() *cobra.Command {
	var replace bool
	var to string
	c := &cobra.Command{
		Use:   "upload <local-file>... ",
		Short: "Upload local files into the project",
		Long: `Upload files of this computer straight into the project's shared folder (any kind of file).
--to is a folder of the project, or the full path of the file when you upload one.`,
		Example: "  wr project upload chair.glb --to Assets/models/\n  wr project upload *.png --to Art/concepts",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			dest := to
			if len(args) > 1 && dest != "" && !strings.HasSuffix(dest, "/") {
				dest += "/"
			}
			for _, local := range args {
				remote := destPath(dest, local)
				r, err := a.call(cmd, "project_upload_url", map[string]any{"project": p, "path": remote, "replace": replace})
				if err != nil {
					return err
				}
				url, err := uploadURL(r.Text())
				if err != nil {
					return err
				}
				if err := putFile(cmd.Context(), url, local); err != nil {
					return fmt.Errorf("%s: %w", local, err)
				}
				fmt.Fprintf(a.out, "✓ %s → %s\n", local, remote)
			}
			return nil
		},
	}
	addProjectFlag(c)
	c.Flags().StringVar(&to, "to", "", "folder (ending in /) or path in the project; default: the root, same name")
	c.Flags().BoolVar(&replace, "replace", false, "replace files with the same name (the old ones go to the trash)")
	return c
}

func (a *app) projectDownloadCmd() *cobra.Command {
	var out string
	var force bool
	c := &cobra.Command{
		Use:     "download <path>",
		Aliases: []string{"dl"},
		Short:   "Download a file or a folder of the project",
		Long: `Download a file (or a folder, up to 200 files) of the project's shared folder to this computer.
It passes through your temporary space, and the copy there is removed at the end.`,
		Example: "  wr project download Assets/models/chair.glb\n  wr project download Art/concepts -o concepts/",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			tmp := fmt.Sprintf("wr-downloads/%d", time.Now().UnixNano())
			r, err := a.call(cmd, "project_pull", map[string]any{"project": p, "path": args[0], "to": tmp})
			if err != nil {
				return err
			}
			defer a.client.CallTool(cmd.Context(), "delete_files", map[string]any{"paths": []string{tmp}}, nil) //nolint:errcheck
			copied := copiedPaths(r.Text())
			if strings.Contains(r.Text(), " more)") {
				l, err := a.call(cmd, "list_files", map[string]any{"path": tmp, "recursive": true, "limit": 1000})
				if err != nil {
					return err
				}
				copied = copiedPaths(l.Text())
			}
			if len(copied) == 0 {
				return a.print(r)
			}
			single := len(copied) == 1 && copied[0] == tmp+"/"+path.Base(strings.TrimRight(args[0], "/"))
			for _, sp := range copied {
				rel := strings.TrimPrefix(sp, tmp+"/")
				local := filepath.FromSlash(rel)
				switch {
				case single && out != "" && !strings.HasSuffix(out, "/") && !strings.HasSuffix(out, string(filepath.Separator)):
					local = out
				case out != "":
					local = filepath.Join(out, local)
				}
				g, err := a.call(cmd, "get_file", map[string]any{"path": sp})
				if err != nil {
					return err
				}
				url, err := downloadURL(g.Text())
				if err != nil {
					return err
				}
				n, err := getFile(cmd.Context(), url, local, force, a.out)
				if err != nil {
					return err
				}
				if local != "-" {
					fmt.Fprintf(a.errOut, "✓ %s (%s)\n", local, humanSize(n))
				}
			}
			return nil
		},
	}
	addProjectFlag(c)
	c.Flags().StringVarP(&out, "output", "o", "", "where to save: a file name, a folder ending in /, or - for standard output")
	c.Flags().BoolVar(&force, "force", false, "replace local files that exist")
	return c
}

func (a *app) projectMoveCmd() *cobra.Command {
	var create bool
	var conflict string
	c := &cobra.Command{
		Use:     "move <path>... <folder>",
		Aliases: []string{"mv"},
		Short:   "Move files or folders inside the project",
		Example: "  wr project move Assets/old/chair.glb Assets/models\n  wr project move a.png b.png \"\"   # to the root",
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			n := len(args) - 1
			return a.show(cmd, "project_move", map[string]any{"project": p, "paths": args[:n], "to": args[n],
				"create": create, "on_conflict": conflict})
		},
	}
	addProjectFlag(c)
	c.Flags().BoolVar(&create, "create", false, "make the folder if it is not there")
	c.Flags().StringVar(&conflict, "on-conflict", "fail", "when the name is taken: fail, rename or replace")
	return c
}

func (a *app) projectRenameCmd() *cobra.Command {
	var conflict string
	c := &cobra.Command{
		Use:   "rename <path> <new-name>",
		Short: "Rename a file or folder of the project",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_rename", map[string]any{"project": p, "path": args[0], "name": args[1],
				"on_conflict": conflict})
		},
	}
	addProjectFlag(c)
	c.Flags().StringVar(&conflict, "on-conflict", "fail", "when the name is taken: fail, rename or replace")
	return c
}

func (a *app) projectRemoveCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "rm <path>...",
		Aliases: []string{"delete"},
		Short:   "Delete files or folders of the project",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			if err := a.confirm(cmd, fmt.Sprintf("Delete %s from project %s?", strings.Join(args, ", "), p)); err != nil {
				return err
			}
			return a.show(cmd, "project_delete", map[string]any{"project": p, "paths": args})
		},
	}
	addProjectFlag(c)
	addYesFlag(c)
	return c
}

func (a *app) projectPullCmd() *cobra.Command {
	var to string
	c := &cobra.Command{
		Use:   "pull <path>",
		Short: "Copy a file or folder of the project into your temporary space",
		Long: `Copy a file or folder of the project into your temporary space, where the image commands can use it
(for example as a reference with wr image generate --ref).`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_pull", map[string]any{"project": p, "path": args[0], "to": to})
		},
	}
	addProjectFlag(c)
	c.Flags().StringVar(&to, "to", "", "folder of the space (default projects/<project>/…)")
	return c
}

func (a *app) projectPushCmd() *cobra.Command {
	var to string
	var replace bool
	c := &cobra.Command{
		Use:     "push <space-path>...",
		Short:   "Copy files of your temporary space into the project, where they stay",
		Example: "  wr project push images/hero.png --to Art/key-art",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			p, err := a.project(cmd)
			if err != nil {
				return err
			}
			return a.show(cmd, "project_push", map[string]any{"project": p, "paths": args, "to": to, "replace": replace})
		},
	}
	addProjectFlag(c)
	c.Flags().StringVar(&to, "to", "", "folder of the project (default: the root)")
	c.Flags().BoolVar(&replace, "replace", false, "replace files with the same name")
	return c
}

func firstArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}
