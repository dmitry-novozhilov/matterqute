package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"matterqute/internal/config"
	"matterqute/internal/mattermcp"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: matterqute-mcp --server https://chat.example.com")
		fmt.Fprintln(os.Stderr, "Uses MATTERQUTE_MCP_TOKEN if set, otherwise the saved Matterqute session for that server.")
		flag.PrintDefaults()
	}
	server := flag.String("server", "", "Mattermost server URL (required)")
	flag.Parse()
	if flag.NArg() != 0 || *server == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(context.Background(), *server); err != nil {
		fmt.Fprintln(os.Stderr, "matterqute-mcp:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, address string) error {
	serverURL, err := mattermcp.ServerURL(address)
	if err != nil {
		return err
	}
	token := os.Getenv("MATTERQUTE_MCP_TOKEN")
	if token == "" {
		dir, err := config.Dir()
		if err != nil {
			return err
		}
		tokens, _ := config.OpenTokens(dir) // без keyring читаем tokens.json, как GUI
		token, err = tokens.Get(serverURL)
		if err != nil {
			return fmt.Errorf("session for %s: %w; sign in in Matterqute or set MATTERQUTE_MCP_TOKEN", serverURL, err)
		}
	}
	return mattermcp.New(serverURL, token).Run(ctx, &mcp.StdioTransport{})
}
