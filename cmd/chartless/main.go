// Command chartless runs coding agents on AnTT proof tasks and computes their verdicts with AnTT itself.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/ravistakumar/chartless/internal/cli"
)

// version is set at build time: go build -ldflags "-X main.version=$(git describe --always --dirty)".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Main(ctx, os.Args[1:], &cli.Env{Version: version})
	stop()
	os.Exit(code)
}
