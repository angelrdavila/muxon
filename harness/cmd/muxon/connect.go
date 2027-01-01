package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/company"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

var connectCmd = &cobra.Command{
	Use:   "connect [address]",
	Short: "Log in to your company's muxon-server",
	Long: `Log in to your company's muxon-server and use its models by default.

It asks for the key that IT gave you and saves it in the OS keyring. Without an
address, it reads the models again from the server you already use.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name, _ := cmd.Flags().GetString("name")
		out := cmd.OutOrStdout()
		var (
			base   string
			models []config.ModelDef
			err    error
		)
		if len(args) == 1 {
			base, models, err = logIn(cmd, name, args[0])
		} else {
			base, models, err = app.RefreshServer(cmd.Context(), name)
			if errors.Is(err, app.ErrNoServer) {
				err = errors.New("not connected yet: run muxon connect <address>")
			}
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "connected to %s\n", base)
		for i, m := range models {
			note := ""
			if i == 0 {
				note = "  (default)"
			}
			fmt.Fprintf(out, "  %s%s\n", m.ID, note)
		}
		return nil
	},
}

var disconnectCmd = &cobra.Command{
	Use:   "disconnect",
	Short: "Stop using your company's muxon-server",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, _ := cmd.Flags().GetString("name")
		if err := app.DisconnectServer(name); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "disconnected from "+name)
		return nil
	},
}

func logIn(cmd *cobra.Command, name, address string) (string, []config.ModelDef, error) {
	base, err := company.BaseURL(address)
	if err != nil {
		return "", nil, err
	}
	if company.SentInClear(base) {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: this address uses plain http, so others on the network can read your key and code")
	}
	key, err := readKey(cmd.InOrStdin(), cmd.ErrOrStderr())
	if err != nil {
		return "", nil, err
	}
	models, err := app.ConnectServer(cmd.Context(), name, base, key)
	return base, models, err
}

func readKey(in io.Reader, prompt io.Writer) (string, error) {
	fmt.Fprint(prompt, "key: ")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if key := strings.TrimSpace(line); key != "" {
		return key, nil
	}
	return "", errors.New("a key is required")
}

func init() {
	for _, c := range []*cobra.Command{connectCmd, disconnectCmd} {
		c.Flags().String("name", app.DefaultServer, "Name for the server, if you use more than one")
		rootCmd.AddCommand(c)
	}
}
