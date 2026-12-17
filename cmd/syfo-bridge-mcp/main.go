package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mitian233/syfo-bridge-go/internal/mcp"
	"github.com/mitian233/syfo-bridge-go/internal/version"
)

func main() {
	configDir := flag.String("config-dir", "", "Configuration directory containing session.json (overrides SYFO_BRIDGE_CONFIG_DIR)")
	sessionPath := flag.String("session", "", "Path to session.json (overrides --config-dir and SYFO_BRIDGE_SESSION)")
	showVersion := flag.Bool("version", false, "Print syfo-bridge-mcp version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("syfo-bridge-mcp %s\n", version.Display(version.Version))
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := mcp.NewServerWithOptions(mcp.ServerOptions{
		ConfigDir:   strings.TrimSpace(*configDir),
		SessionPath: strings.TrimSpace(*sessionPath),
	})
	if err := srv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
