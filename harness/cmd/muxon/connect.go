package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/company"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

const defaultCompany = "company"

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
		var base, key string
		if len(args) == 1 {
			var err error
			if base, err = company.BaseURL(args[0]); err != nil {
				return err
			}
			if sentInClear(base) {
				fmt.Fprintln(cmd.ErrOrStderr(), "warning: this address uses plain http, so others on the network can read your key and code")
			}
			if key, err = readKey(cmd.InOrStdin(), cmd.ErrOrStderr()); err != nil {
				return err
			}
		} else {
			cat, err := config.LoadCatalog()
			if err != nil {
				return err
			}
			if !cat.Providers[name].MuxonServer {
				return errors.New("not connected yet: run muxon connect <address>")
			}
			base = cat.Providers[name].BaseURL
			if key, err = config.ResolveProviderKey("", name); err != nil {
				return err
			}
		}
		models, err := company.NewClient(base, key).Models(cmd.Context(), name)
		if err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		if err := config.SaveCompany(name, base, models); err != nil {
			return err
		}
		if err := config.StoreProviderKey(name, key); err != nil {
			return fmt.Errorf("save key: %w", err)
		}
		if err := config.SaveLastProvider(name); err != nil {
			return err
		}
		if err := config.SaveLastModel(models[0].Model); err != nil {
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
		if err := config.RemoveCompany(name); err != nil {
			return err
		}
		if err := config.DeleteProviderKey(name); err != nil {
			return fmt.Errorf("delete key: %w", err)
		}
		if config.LastProvider() == name {
			if err := config.SaveLastProvider(""); err != nil {
				return err
			}
		}
		fmt.Fprintln(cmd.OutOrStdout(), "disconnected from "+name)
		return nil
	},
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

func sentInClear(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback())
}

func init() {
	for _, c := range []*cobra.Command{connectCmd, disconnectCmd} {
		c.Flags().String("name", defaultCompany, "Name for the server, if you use more than one")
		rootCmd.AddCommand(c)
	}
}
