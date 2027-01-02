package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// maxValue is the most bytes that are read as the value of a secret. Every keychain takes less.
const maxValue = 64 << 10

// readHidden is replaced in tests.
var readHidden = hiddenLine

var secretsCmd = &cobra.Command{
	Use:   "secrets",
	Short: "Manage the secrets that the model can use without seeing them",
	Long: "List the secrets that the model can use without seeing them, such as tokens.\n\n" + app.AboutSecrets + "\n\n" +
		"The commands add and replace ask for the value without showing it. They read it from the\n" +
		"standard input if that is a file or a pipe, also with several lines.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		all, err := app.Secrets()
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if len(all) == 0 {
			_, err := fmt.Fprintln(out, "no secrets. Save one with: muxon secrets add <name>")
			return err
		}
		table := tabwriter.NewWriter(out, 0, 0, 3, ' ', 0)
		for _, s := range all {
			if _, err := fmt.Fprintf(table, "%s\t%s\t%s\n", s.Name, app.SecretUse(s), s.Description); err != nil {
				return err
			}
		}
		return table.Flush()
	},
}

var secretsAddCmd = &cobra.Command{
	Use:   "add <name>",
	Short: "Save a secret in the keychain of the system",
	Example: "  muxon secrets add GH_TOKEN --description \"GitHub, only reads\"\n" +
		"  muxon secrets add STAGING_LOGIN --site https://staging.example.com",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := onlyByUser(); err != nil {
			return err
		}
		s := secret.Secret{Name: args[0]}
		readSecretFlags(cmd, &s, true)
		value, err := secretValue(cmd)
		if err != nil {
			return err
		}
		if err := app.AddSecret(s, value); err != nil {
			return err
		}
		return printSecret(cmd, "saved ", s.Name)
	},
}

var secretsReplaceCmd = &cobra.Command{
	Use:   "replace <name>",
	Short: "Save another value for a secret",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := onlyByUser(); err != nil {
			return err
		}
		if _, err := app.FindSecret(args[0]); err != nil {
			return err
		}
		value, err := secretValue(cmd)
		if err != nil {
			return err
		}
		if err := app.ReplaceSecret(args[0], value); err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "replaced the value of %s\n", args[0])
		return err
	},
}

var secretsEditCmd = &cobra.Command{
	Use:   "edit <name>",
	Short: "Change what a secret is for and where it may be used",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := onlyByUser(); err != nil {
			return err
		}
		s, err := app.FindSecret(args[0])
		if err != nil {
			return err
		}
		if !readSecretFlags(cmd, &s, false) {
			return errors.New("say what to change, such as --description, --site or --commands=false")
		}
		if err := app.ChangeSecret(s, ""); err != nil {
			return err
		}
		return printSecret(cmd, "", s.Name)
	},
}

var secretsRemoveCmd = &cobra.Command{
	Use:     "remove <name>",
	Aliases: []string{"rm"},
	Short:   "Delete a secret and its value",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := onlyByUser(); err != nil {
			return err
		}
		if err := app.RemoveSecret(args[0]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", args[0])
		return err
	},
}

// readSecretFlags puts the flags that the user set, or all of them, into s. It reports whether
// there were any.
func readSecretFlags(cmd *cobra.Command, s *secret.Secret, all bool) bool {
	flags := cmd.Flags()
	about, commands, sites := flags.Changed("description"), flags.Changed("commands"), flags.Changed("site")
	if about || all {
		s.Description, _ = flags.GetString("description")
	}
	if commands || all {
		s.Commands, _ = flags.GetBool("commands")
		s.Commands = s.Commands && (commands || !sites)
	}
	if sites {
		s.Sites, _ = flags.GetStringSlice("site")
	}
	return about || commands || sites
}

// printSecret says what was saved and where it may be used.
func printSecret(cmd *cobra.Command, before, name string) error {
	s, err := app.FindSecret(name)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s%s: %s\n", before, s.Name, app.SecretUse(s))
	return err
}

// onlyByUser refuses changes by a command of the model. It is no protection against a program
// that wants to get around it, because that runs as the user.
func onlyByUser() error {
	if os.Getenv(subproc.YieldsEnv) != "" {
		return errors.New("only the user can change secrets, in a terminal of their own or in the settings of the desktop app")
	}
	return nil
}

func secretValue(cmd *cobra.Command) (string, error) {
	in := cmd.InOrStdin()
	if onTerminal(in) {
		if _, err := fmt.Fprint(cmd.ErrOrStderr(), "value (it stays hidden): "); err != nil {
			return "", err
		}
		value, err := readHidden(cmd.Context(), in)
		_, lineErr := fmt.Fprintln(cmd.ErrOrStderr())
		return value, errors.Join(err, lineErr)
	}
	value, err := io.ReadAll(io.LimitReader(in, maxValue+1))
	if err != nil {
		return "", fmt.Errorf("read the value: %w", err)
	}
	if len(value) > maxValue {
		return "", errors.New("the value is too long for a secret")
	}
	return string(value), nil
}

// hiddenLine reads a line from a terminal that does not show it. The terminal shows what the
// user types again afterwards, also after Ctrl+C.
func hiddenLine(ctx context.Context, in io.Reader) (string, error) {
	file, ok := in.(*os.File)
	if !ok || !term.IsTerminal(int(file.Fd())) {
		return "", errors.New("this terminal can't hide what you type. Use another one, or send the value through a pipe")
	}
	fd := int(file.Fd())
	before, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("hide what you type: %w", err)
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	type line struct {
		text []byte
		err  error
	}
	read := make(chan line, 1)
	go func() {
		text, err := term.ReadPassword(fd)
		read <- line{text, err}
	}()
	select {
	case got := <-read:
		return string(got.text), got.err
	case <-ctx.Done():
		return "", errors.Join(errors.New("cancelled"), term.Restore(fd, before))
	}
}

func init() {
	for _, c := range []*cobra.Command{secretsAddCmd, secretsEditCmd} {
		c.Flags().String("description", "", "What the secret is for. The model reads it")
		c.Flags().Bool("commands", true, "Let commands use it, each after you allowed it. A new secret with --site is not for commands unless you set this")
		c.Flags().StringSlice("site", nil, "Website in whose fields it may be typed, each time after you allowed it, such as https://example.com. Repeat it for more. An empty one removes them")
	}
	secretsCmd.AddCommand(secretsAddCmd, secretsReplaceCmd, secretsEditCmd, secretsRemoveCmd)
	rootCmd.AddCommand(secretsCmd)
}
