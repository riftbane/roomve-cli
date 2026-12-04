package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func isWindows() bool { return runtime.GOOS == "windows" }

// --- the temporary space --------------------------------------------------------------------------------------------

func (a *app) fileCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "file",
		Aliases: []string{"files", "space"},
		Short:   "Your temporary space (files kept 7 days)",
		Long: `Your temporary space on Roomve: generated images, uploads to use as references, copies pulled from
projects. Every file is deleted some days after it was written: what must stay goes into a project with
wr project push.`,
	}
	var recursive bool
	var limit int
	list := &cobra.Command{
		Use:     "list [<folder>]",
		Aliases: []string{"ls"},
		Short:   "List a folder of the space",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.show(cmd, "list_files", map[string]any{"path": firstArg(args), "recursive": recursive, "limit": limit})
		},
	}
	list.Flags().BoolVarP(&recursive, "recursive", "r", false, "include the files of all subfolders")
	list.Flags().IntVar(&limit, "limit", 200, "max entries (1–1000)")

	info := &cobra.Command{
		Use:   "url <path>",
		Short: "Size and download link of a file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.show(cmd, "get_file", map[string]any{"path": args[0]})
		},
	}

	var out string
	var force bool
	download := &cobra.Command{
		Use:     "download <path>...",
		Aliases: []string{"dl", "get"},
		Short:   "Download files of the space",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, sp := range args {
				g, err := a.call(cmd, "get_file", map[string]any{"path": sp})
				if err != nil {
					return err
				}
				url, err := downloadURL(g.Text())
				if err != nil {
					return err
				}
				local := path.Base(sp)
				if out != "" {
					if len(args) > 1 || strings.HasSuffix(out, "/") || strings.HasSuffix(out, string(filepath.Separator)) {
						local = filepath.Join(out, local)
					} else {
						local = out
					}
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
	download.Flags().StringVarP(&out, "output", "o", "", "file name, folder ending in /, or - for standard output")
	download.Flags().BoolVar(&force, "force", false, "replace local files that exist")

	var to string
	upload := &cobra.Command{
		Use:     "upload <local-file>...",
		Short:   "Upload local files into the space (for example as references for images)",
		Example: "  wr file upload sketch.png --to refs/",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dest := to
			if dest == "" {
				dest = "uploads/"
			}
			if len(args) > 1 && !strings.HasSuffix(dest, "/") {
				dest += "/"
			}
			for _, local := range args {
				remote := destPath(dest, local)
				r, err := a.call(cmd, "create_upload_url", map[string]any{"path": remote})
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
	upload.Flags().StringVar(&to, "to", "", "folder (ending in /) or path in the space (default uploads/)")

	rm := &cobra.Command{
		Use:     "rm <path>...",
		Aliases: []string{"delete"},
		Short:   "Delete files or folders of the space",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.confirm(cmd, "Delete "+strings.Join(args, ", ")+" from your space?"); err != nil {
				return err
			}
			return a.show(cmd, "delete_files", map[string]any{"paths": args})
		},
	}
	addYesFlag(rm)
	c.AddCommand(list, info, download, upload, rm)
	return c
}

// --- images ---------------------------------------------------------------------------------------------------------

var imageOutRE = regexp.MustCompile(`(?m)^- (\S.*?) \([^)]*\)\n  (https?://\S+)`)

func (a *app) imageCmd() *cobra.Command {
	c := &cobra.Command{
		Use:     "image",
		Aliases: []string{"img"},
		Short:   "Generate and edit images with Gemini",
	}
	var ratio, size, model, name, folder, out string
	var count int
	var refs []string
	var transparent, think, dl bool

	finish := func(cmd *cobra.Command, tool string, args map[string]any) error {
		args["image_size"], args["count"], args["transparent_background"] = size, count, transparent
		args["filename"], args["folder"] = name, folder
		if len(refs) > 0 {
			args["reference_images"] = refs
		}
		if ratio != "" {
			args["aspect_ratio"] = ratio
		}
		if model != "" {
			args["model"] = model
		}
		if think {
			args["thinking"] = "high"
		}
		r, err := a.call(cmd, tool, args)
		if err != nil {
			return err
		}
		if err := a.print(r); err != nil {
			return err
		}
		if !dl {
			return nil
		}
		for _, m := range imageOutRE.FindAllStringSubmatch(r.Text(), -1) {
			local := filepath.Join(out, path.Base(m[1]))
			n, err := getFile(cmd.Context(), m[2], local, false, a.out)
			if err != nil {
				return err
			}
			fmt.Fprintf(a.errOut, "✓ saved %s (%s)\n", local, humanSize(n))
		}
		return nil
	}
	flags := func(s *cobra.Command, defRatio string) {
		s.Flags().StringVarP(&ratio, "ratio", "r", defRatio, "aspect ratio: 1:1, 16:9, 9:16, 4:3, 3:4, 3:2, 2:3, 5:4, 4:5, 21:9…")
		s.Flags().StringVarP(&size, "size", "s", "1K", "512 (flash only), 1K, 2K or 4K")
		s.Flags().IntVarP(&count, "count", "n", 1, "variants, 1–4")
		s.Flags().StringSliceVar(&refs, "ref", nil, "reference image in your space (repeat it; upload with wr file upload)")
		s.Flags().BoolVarP(&transparent, "transparent", "t", false, "PNG with transparent background")
		s.Flags().StringVar(&name, "name", "", "file name without extension")
		s.Flags().StringVar(&folder, "folder", "images", "folder of the space")
		s.Flags().StringVarP(&model, "model", "m", "", "gemini-3.1-flash-image, gemini-nano-banana-2.1, gemini-3.1-flash-lite-image, gemini-3-pro-image")
		s.Flags().BoolVar(&think, "think", false, "let the model reason more (complex scenes, text)")
		s.Flags().BoolVarP(&dl, "download", "d", false, "also save the images here")
		s.Flags().StringVarP(&out, "output", "o", ".", "with --download: the local folder")
	}
	gen := &cobra.Command{
		Use:     "generate <prompt>",
		Aliases: []string{"gen", "new"},
		Short:   "Generate images from a description",
		Example: "  wr image generate \"isometric pixel-art blacksmith forge, warm light\" -n 2 -d\n" +
			"  wr image generate \"same character, running\" --ref images/hero.png -r 16:9",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return finish(cmd, "generate_image", map[string]any{"prompt": strings.Join(args, " ")})
		},
	}
	flags(gen, "1:1")
	edit := &cobra.Command{
		Use:     "edit <space-image> <what to change>",
		Short:   "Change an image of your space",
		Example: "  wr image edit images/hero.png \"night sky in the background, keep the character\" -d",
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return finish(cmd, "edit_image", map[string]any{"image": args[0], "prompt": strings.Join(args[1:], " ")})
		},
	}
	flags(edit, "")
	var search string
	var limit int
	history := &cobra.Command{
		Use:     "history",
		Aliases: []string{"generations"},
		Short:   "Your last image generations",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.show(cmd, "list_generations", map[string]any{"search": search, "limit": limit})
		},
	}
	history.Flags().StringVar(&search, "search", "", "words of the prompt")
	history.Flags().IntVar(&limit, "limit", 15, "how many (1–50)")
	c.AddCommand(gen, edit, history)
	return c
}

// --- any tool, like `gh api` ----------------------------------------------------------------------------------------

func (a *app) toolCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "tool",
		Short: "Call any tool of Roomve MCP directly",
		Long: `List and call the tools of Roomve MCP, also those without a command of their own (distributions of
releases, wiki domains…). Arguments: -f key=value sends a string; -F key=value sends JSON (numbers, true,
lists like '["a","b"]'), or the content of a file with key=@file.`,
	}
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "The tools of the server",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tools, err := a.client.ListTools(cmd.Context())
			if err != nil {
				return err
			}
			if a.jsonOut {
				enc := json.NewEncoder(a.out)
				enc.SetIndent("", "  ")
				return enc.Encode(tools)
			}
			sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
			w := tabwriter.NewWriter(a.out, 0, 2, 2, ' ', 0)
			for _, t := range tools {
				fmt.Fprintf(w, "%s\t%s\n", t.Name, t.Title)
			}
			return w.Flush()
		},
	}
	describe := &cobra.Command{
		Use:   "describe <tool>",
		Short: "What a tool does and its arguments",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			tools, err := a.client.ListTools(cmd.Context())
			if err != nil {
				return err
			}
			for _, t := range tools {
				if t.Name != args[0] {
					continue
				}
				fmt.Fprintf(a.out, "%s — %s\n\n%s\n\nArguments:\n", t.Name, t.Title, strings.TrimSpace(t.Description))
				var schema struct {
					Properties map[string]struct {
						Type        any    `json:"type"`
						Description string `json:"description"`
						Default     any    `json:"default"`
						Enum        []any  `json:"enum"`
						AnyOf       []struct {
							Type any `json:"type"`
						} `json:"anyOf"`
					} `json:"properties"`
					Required []string `json:"required"`
				}
				_ = json.Unmarshal(t.InputSchema, &schema)
				req := map[string]bool{}
				for _, r := range schema.Required {
					req[r] = true
				}
				names := make([]string, 0, len(schema.Properties))
				for n := range schema.Properties {
					names = append(names, n)
				}
				sort.Strings(names)
				if len(names) == 0 {
					fmt.Fprintln(a.out, "  (none)")
				}
				for _, n := range names {
					p := schema.Properties[n]
					typ := fmt.Sprint(p.Type)
					if p.Type == nil && len(p.AnyOf) > 0 {
						var ts []string
						for _, x := range p.AnyOf {
							ts = append(ts, fmt.Sprint(x.Type))
						}
						typ = strings.Join(ts, "|")
					}
					extra := ""
					if req[n] {
						extra = ", required"
					} else if p.Default != nil {
						extra = fmt.Sprintf(", default %v", p.Default)
					}
					if len(p.Enum) > 0 {
						extra += fmt.Sprintf(", one of %v", p.Enum)
					}
					fmt.Fprintf(a.out, "  %s (%s%s)\n      %s\n", n, typ, extra, p.Description)
				}
				return nil
			}
			return fmt.Errorf("no tool %q: see `wr tool list`", args[0])
		},
	}
	var strFields, rawFields []string
	call := &cobra.Command{
		Use:   "call <tool>",
		Short: "Call a tool with arguments",
		Example: "  wr tool call dist_status -f project=Vespera\n" +
			"  wr tool call project_tasks -f project=Vespera -f status=all\n" +
			"  wr tool call delete_files -F 'paths=[\"images/old.png\"]'",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := map[string]any{}
			for _, f := range strFields {
				k, v, ok := strings.Cut(f, "=")
				if !ok {
					return fmt.Errorf("-f %q: write key=value", f)
				}
				in[k] = v
			}
			for _, f := range rawFields {
				k, v, ok := strings.Cut(f, "=")
				if !ok {
					return fmt.Errorf("-F %q: write key=value", f)
				}
				if strings.HasPrefix(v, "@") {
					data, err := os.ReadFile(v[1:])
					if err != nil {
						return err
					}
					in[k] = string(data)
					continue
				}
				var x any
				if err := json.Unmarshal([]byte(v), &x); err != nil {
					x = v
				}
				in[k] = x
			}
			if _, ok := in["project"]; !ok {
				if p, err := a.project(cmd); err == nil && toolTakesProject(args[0]) {
					in["project"] = p
				}
			}
			return a.show(cmd, args[0], in)
		},
	}
	call.Flags().StringArrayVarP(&strFields, "field", "f", nil, "string argument key=value")
	call.Flags().StringArrayVarP(&rawFields, "raw-field", "F", nil, "JSON argument key=value, or key=@file")
	addProjectFlag(call)
	c.AddCommand(list, describe, call)
	return c
}

func toolTakesProject(name string) bool {
	for _, p := range []string{"project_", "task_", "epic_", "wiki_", "github_", "dist_", "site_"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
