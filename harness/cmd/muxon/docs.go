package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

var docsCmd = &cobra.Command{
	Use:   "docs [text]",
	Short: "List the documents and mock-ups of the project",
	Long: "List the documents and mock-ups of the project, or with --all of every project.\n" +
		"A text lists only those that have its words in their names, folders or projects.\n\n" +
		"The other commands take a name, a path or an id.",
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		list, err := docsList(cmd)
		if err != nil {
			return err
		}
		list = list.Search(strings.Join(args, " "))
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return printDocsJSON(cmd, list)
		}
		return printDocs(cmd, list)
	},
}

func docsList(cmd *cobra.Command) (app.DocumentList, error) {
	project, err := docsProject(cmd)
	if err != nil {
		return app.DocumentList{}, err
	}
	return app.Documents(cmd.Context(), project)
}

// docsProject returns the folder of the project, or "" for all projects.
func docsProject(cmd *cobra.Command) (string, error) {
	if all, _ := cmd.Flags().GetBool("all"); all {
		return "", nil
	}
	dir, err := workspaceDir(cmd)
	if err != nil {
		return "", err
	}
	return app.ProjectOf(cmd.Context(), dir), nil
}

func printDocs(cmd *cobra.Command, list app.DocumentList) error {
	out := cmd.OutOrStdout()
	groups := list.Groups()
	if len(groups) == 0 {
		fmt.Fprintln(out, "no documents")
		return nil
	}
	all, _ := cmd.Flags().GetBool("all")
	table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
	project := ""
	for _, group := range groups {
		if all && group.Project != project {
			project = group.Project
			if _, err := fmt.Fprintln(table, cmp.Or(list.ChatName(project), project)); err != nil {
				return err
			}
		}
		indent := ""
		if group.Folder != "" {
			fmt.Fprintln(table, group.Folder+"/")
			indent = "  "
		}
		for _, d := range group.Documents {
			fmt.Fprintf(table, "%s%s\t%s\n", indent, d.Name(), d.Describe(time.Now()))
		}
	}
	return table.Flush()
}

func printDocsJSON(cmd *cobra.Command, list app.DocumentList) error {
	type row struct {
		ID      string    `json:"id"`
		Project string    `json:"project"`
		Folder  string    `json:"folder,omitempty"`
		Name    string    `json:"name"`
		Path    string    `json:"path"`
		File    string    `json:"file,omitempty"`
		Kind    string    `json:"kind,omitempty"`
		Shown   time.Time `json:"shown"`
	}
	rows := []row{}
	for _, d := range list.Documents {
		rows = append(rows, row{d.ID, d.Project, d.Folder, d.Name(), d.Path, d.File, string(d.Kind), d.Shown})
	}
	encoder := json.NewEncoder(cmd.OutOrStdout())
	encoder.SetIndent("", "  ")
	return encoder.Encode(rows)
}

// docsAction returns a command that does something with one document.
func docsAction(use, short string, args int, run func(cmd *cobra.Command, d app.Document, args []string) error) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: cobra.ExactArgs(args),
		RunE: func(cmd *cobra.Command, args []string) error {
			list, err := docsList(cmd)
			if err != nil {
				return err
			}
			d, err := list.Find(args[0])
			if err != nil {
				return err
			}
			return run(cmd, d, args[1:])
		},
	}
}

var docsOpenCmd = docsAction("open <document>", "Show a document in the browser, or in its own program", 1,
	func(cmd *cobra.Command, d app.Document, _ []string) error {
		if !d.Kind.HasPage() {
			return d.OpenInProgram()
		}
		ctx, stop := app.UntilQuit(cmd.Context())
		defer stop()
		var viewer app.DocumentViewer
		page, err := viewer.OpenDocument(ctx, d.ID)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		fmt.Fprintf(out, "%s\nThe page changes with its file. Press ctrl+c to end it.\n", page.URL)
		if err := subproc.OpenPage(page.URL); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "open the address yourself, because no browser could be opened: %v\n", err)
		}
		<-ctx.Done()
		return viewer.Close()
	})

var docsRenameCmd = docsAction("rename <document> <name>", `Give a document a name, or "" for the one of its file`, 2,
	func(cmd *cobra.Command, d app.Document, args []string) error {
		return app.RenameDocument(cmd.Context(), d.ID, args[0])
	})

var docsMoveCmd = docsAction("move <document> <folder>", `Put a document into a folder of the list, or "" for none`, 2,
	func(cmd *cobra.Command, d app.Document, args []string) error {
		return app.MoveDocument(cmd.Context(), d.ID, args[0])
	})

var docsRemoveCmd = docsAction("remove <document>", "Take a document off the list, or delete a mock-up", 1,
	func(cmd *cobra.Command, d app.Document, _ []string) error {
		if yes, _ := cmd.Flags().GetBool("yes"); d.IsMockup() && !yes {
			return errors.New(d.DescribeRemoval() + " Add --yes to do it")
		}
		return app.RemoveDocument(cmd.Context(), d.ID)
	})

var docsExportCmd = docsAction("export <document> <file>", "Write a document into a .pdf or .docx file", 2,
	func(cmd *cobra.Command, d app.Document, args []string) error {
		file, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		if replace, _ := cmd.Flags().GetBool("replace"); !replace {
			if _, err := os.Lstat(file); err == nil {
				return fmt.Errorf("%s is already there. Add --replace to replace it", args[0])
			}
		}
		if err := app.ExportDocument(cmd.Context(), d.ID, file); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "wrote "+file)
		return nil
	})

var docsAddCmd = &cobra.Command{
	Use: "add <file>", Short: "Add a file of the project to its documents", Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := workspaceDir(cmd)
		if err != nil {
			return err
		}
		file, err := filepath.Abs(args[0])
		if err != nil {
			return err
		}
		d, err := app.AddDocument(cmd.Context(), app.ProjectOf(cmd.Context(), dir), file)
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "added "+d.Name())
		return nil
	},
}

var docsFolderCmd = &cobra.Command{
	Use: "folder <name> [new name]", Short: "Make, rename or remove a folder of the list", Args: cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := workspaceDir(cmd)
		if err != nil {
			return err
		}
		project := app.ProjectOf(cmd.Context(), dir)
		remove, _ := cmd.Flags().GetBool("remove")
		switch {
		case remove && len(args) == 2:
			return errors.New("give either a new name or --remove")
		case remove:
			return app.RemoveDocumentFolder(cmd.Context(), project, args[0])
		case len(args) == 2:
			return app.RenameDocumentFolder(cmd.Context(), project, args[0], args[1])
		default:
			return app.AddDocumentFolder(cmd.Context(), project, args[0])
		}
	},
}

func init() {
	docsCmd.PersistentFlags().BoolP("all", "a", false, "The documents of every project")
	docsCmd.Flags().Bool("json", false, "Print JSON")
	docsRemoveCmd.Flags().Bool("yes", false, "Delete a mock-up")
	docsExportCmd.Flags().Bool("replace", false, "Replace the file if it is there")
	docsFolderCmd.Flags().Bool("remove", false, "Remove the folder. Its documents stay in the list")
	docsCmd.AddCommand(docsOpenCmd, docsAddCmd, docsRenameCmd, docsMoveCmd, docsRemoveCmd, docsExportCmd, docsFolderCmd)
	rootCmd.AddCommand(docsCmd)
}
