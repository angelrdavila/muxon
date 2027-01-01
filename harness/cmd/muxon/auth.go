package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// openPage and onTerminal are replaced in tests.
var (
	openPage   = subproc.OpenPage
	onTerminal = func(in io.Reader) bool {
		file, ok := in.(*os.File)
		return ok && (isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd()))
	}
)

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Sign in to providers and store their keys",
}

var authLoginCmd = &cobra.Command{
	Use:   "login <provider>",
	Short: "Sign in to a provider, or save its key in the OS keyring",
	Long: `Sign in to a provider in the browser, or save its key in the OS keyring.

On a terminal it asks which of the two you want, if the provider offers a sign-in. It
reads a key from the standard input otherwise.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, in := args[0], bufio.NewReader(cmd.InOrStdin())
		key, _ := cmd.Flags().GetString("key")
		browser, _ := cmd.Flags().GetBool("browser")
		if key == "" && !browser {
			choice, ok := app.FindProvider(id)
			offer := ok && choice.ID == id && choice.CanSignIn() && onTerminal(cmd.InOrStdin())
			if offer {
				fmt.Fprintf(cmd.ErrOrStderr(), "%s: press Enter to open your browser.\nOr paste an API key.\n", choice.SignInLabel())
			}
			fmt.Fprint(cmd.ErrOrStderr(), "key: ")
			line, err := in.ReadString('\n')
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			key = strings.TrimSpace(line)
			browser = offer && key == "" && err == nil
		}
		if browser {
			return signIn(cmd, id, in)
		}
		if err := app.SaveKey(cmd.Context(), id, key); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "stored key for %s\n", id)
		return nil
	},
}

var authLogoutCmd = &cobra.Command{
	Use:   "logout <provider>",
	Short: "Sign out of a provider and delete its saved key",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		said, err := app.LogOut(cmd.Context(), args[0])
		if said != "" {
			fmt.Fprintln(cmd.OutOrStdout(), said)
		}
		return err
	},
}

// signIn waits until the user signed in to a provider in the browser. Meanwhile it takes
// what they paste, because a browser on another computer can't come back to this one.
func signIn(cmd *cobra.Command, id string, in *bufio.Reader) error {
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	attempt, err := app.StartSignIn(ctx, id)
	if err != nil {
		return err
	}
	defer attempt.Close()
	out := cmd.ErrOrStderr()
	fmt.Fprintf(out, "Sign in on this page:\n\n%s\n\n", attempt.URL)
	if err := openPage(attempt.URL); err != nil {
		fmt.Fprintf(out, "muxon could not open a browser (%v), so open the page yourself.\n", err)
	}
	fmt.Fprintln(out, "If the browser runs on another computer, it ends on a page that does not load. Paste the address of that page here.")

	type finished struct {
		said string
		err  error
	}
	end, lines := make(chan finished, 1), make(chan string)
	go func() {
		said, err := attempt.Finish(ctx)
		end <- finished{said, err}
	}()
	go readLines(ctx, in, lines)
	for {
		select {
		case line := <-lines:
			if err := attempt.Paste(line); err != nil {
				fmt.Fprintln(out, err)
			}
		case done := <-end:
			if done.err != nil {
				return cmp.Or(context.Cause(ctx), done.err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s\nTo use it, start muxon and type: /providers %s\n", done.said, id)
			return nil
		}
	}
}

// readLines sends the lines of in that are not empty, until it ends or nobody wants them.
func readLines(ctx context.Context, in *bufio.Reader, lines chan<- string) {
	for {
		line, err := in.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			select {
			case lines <- line:
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func init() {
	authLoginCmd.Flags().String("key", "", "Provider key (prefer stdin; never written to the catalog)")
	authLoginCmd.Flags().Bool("browser", false, "Sign in in the browser without asking for a key")
	authLoginCmd.MarkFlagsMutuallyExclusive("key", "browser")
	authCmd.AddCommand(authLoginCmd, authLogoutCmd)
	rootCmd.AddCommand(authCmd)
}
