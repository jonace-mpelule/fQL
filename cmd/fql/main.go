package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jonace-mpelule/fQL/internal/cli"
	"github.com/jonace-mpelule/fQL/internal/editor"
)

// version is supplied by the build; direct go run invocations use dev.
var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "lsp" {
		if err := editor.Serve(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "fql lsp:", err)
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.RunContext(ctx, os.Args[1:], os.Stdout, os.Stderr, version)
	stop()
	os.Exit(code)
}
