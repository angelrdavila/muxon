package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

var modelsAddCmd = &cobra.Command{
	Use:   "add <link, file, folder or address>",
	Short: "Add a model that runs on this computer",
	Long: `Add a model that llama.cpp runs on this computer. muxon installs llama.cpp if it is missing.

The source is ` + app.SourceHint + `. A link is downloaded. Your own files stay where
they are.`,
	Example: `  muxon models add https://huggingface.co/<owner>/<model>-GGUF
  muxon models add ~/models
  muxon models add http://localhost:8080`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := fileProvider(cmd)
		if err != nil {
			return err
		}
		ctx, stop := app.UntilQuit(cmd.Context())
		defer stop()
		progress := progressLine{out: cmd.ErrOrStderr(), live: onTerminal(cmd.InOrStdin())}
		added, err := app.AddModels(ctx, id, args[0], progress.show)
		progress.end()
		if choices, ok := errors.AsType[*app.ModelChoices](err); ok {
			fmt.Fprintf(cmd.ErrOrStderr(), "%s has %d models. Add one of them:\n", choices.Source, len(choices.Choices))
			for _, c := range choices.Choices {
				fmt.Fprintf(cmd.ErrOrStderr(), "\n  %s\n  muxon models add %s\n", app.ChoiceText(c), c.Source)
			}
			cmd.SilenceErrors = true
			return exitError{code: 3, msg: err.Error()}
		}
		if ctx.Err() != nil {
			return errors.New("stopped; the same command goes on with the download")
		}
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		fmt.Fprintln(out, added)
		fmt.Fprintf(out, "In a chat: /providers %s\n", id)
		if len(added.Models) > 0 {
			fmt.Fprintf(out, "Without a chat: muxon run --model %q -p <goal>\n", id+"/"+added.Models[0])
		}
		return nil
	},
}

var modelsLocalCmd = &cobra.Command{
	Use:   "local",
	Short: "List the models that you added on this computer",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		id, err := fileProvider(cmd)
		if err != nil {
			return err
		}
		entries, err := app.AddedTo(id)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if len(entries) == 0 {
			fmt.Fprintln(out, app.ErrNoModels)
		}
		for _, e := range entries {
			fmt.Fprintf(out, "%s  (%s)\n", e.Name, e.Text)
			for _, model := range e.Models {
				fmt.Fprintf(out, "  %s/%s\n", id, model)
			}
			if e.Problem != "" {
				fmt.Fprintf(out, "  not usable: %s\n", strings.ReplaceAll(e.Problem, "\n", "\n  not usable: "))
			}
		}
		return nil
	},
}

var modelsRemoveCmd = &cobra.Command{
	Use:   "remove <name, file, folder or address>",
	Short: "Remove a model that you added on this computer",
	Long: `Remove what muxon models add has added. A model that muxon downloaded is deleted. Your own
files stay where they are, and muxon only stops using them.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := fileProvider(cmd)
		if err != nil {
			return err
		}
		said, err := app.RemoveModels(id, strings.TrimPrefix(args[0], id+"/"))
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), said)
		return nil
	},
}

// fileProvider returns the provider that the user names, or the one that runs model files.
func fileProvider(cmd *cobra.Command) (string, error) {
	if name, _ := cmd.Flags().GetString("provider"); name != "" {
		return name, nil
	}
	c, err := app.FileProvider()
	return c.ID, err
}

// progressLine shows how far a download is, on one line if out is a terminal.
type progressLine struct {
	out   io.Writer
	live  bool
	shown int
	// begun is the start of the last text, which names the download.
	begun string
}

func (p *progressLine) show(text string) {
	if p.live {
		fmt.Fprintf(p.out, "\r%s%s", text, strings.Repeat(" ", max(p.shown-len(text), 0)))
		p.shown = len(text)
		return
	}
	if name, _, _ := strings.Cut(text, ": "); name != p.begun {
		p.begun = name
		fmt.Fprintln(p.out, text)
	}
}

func (p *progressLine) end() {
	if p.shown > 0 {
		fmt.Fprintln(p.out)
	}
}

func init() {
	for _, c := range []*cobra.Command{modelsAddCmd, modelsLocalCmd, modelsRemoveCmd} {
		c.Flags().String("provider", "", "Provider to change, if more than one runs model files")
		modelsCmd.AddCommand(c)
	}
}
