package cli

import (
	"context"
	"fmt"
	"io"
	"os"
)

func Run(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, getenv func(string) string) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	switch args[0] {
	case "user":
		return runUser(ctx, args[1:], stdin, stdout, stderr, getenv)
	case "serve":
		fmt.Fprintln(stderr, "serve command not yet implemented")
		return 1
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: spiel <command> [args]")
	fmt.Fprintln(w, "commands:")
	fmt.Fprintln(w, "  serve   start the spiel HTTP and WebSocket server")
	fmt.Fprintln(w, "  user    manage user accounts (add, passwd, delete, list)")
}
