package main

import (
	"context"
	"fmt"
	"os"

	"github.com/MartinSimango/ticketer/internal/mcp"
)

func runMCP() int {
	if err := mcp.ServeStdio(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ticketer:", err)
		return 1
	}
	return 0
}
