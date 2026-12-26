package cli

import (
	"context"
	"fmt"
	"io"
	"os"
)

func Run(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer, getenv func(string) string) int {
	fmt.Fprintln(stderr, "spiel CLI not yet implemented")
	return 1
}
