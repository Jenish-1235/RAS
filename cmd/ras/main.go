// Command ras is the single RAS binary: the control plane server, the MCP
// bridge for agents, and the CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Jenish-1235/ras/internal/server"
	"github.com/Jenish-1235/ras/internal/version"
	"github.com/Jenish-1235/ras/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := rootCmd().ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "ras",
		Short:         "Release Any System: agent-native release engineering control plane",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(serverCmd(), mcpCmd(), versionCmd())
	return root
}

func serverCmd() *cobra.Command {
	var cfg server.Config
	cmd := &cobra.Command{
		Use:   "server",
		Short: "Run the control plane: API, MCP endpoint and dashboard",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return server.Run(cmd.Context(), cfg, web.Dist())
		},
	}
	cmd.Flags().StringVar(&cfg.Addr, "addr", ":8080", "address to listen on")
	return cmd
}

func mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Run a local MCP server over stdio for agents",
		RunE: func(*cobra.Command, []string) error {
			return errors.New("ras mcp is not implemented yet")
		},
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "ras %s (%s)\n", version.Version, version.Commit)
		},
	}
}
