package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/yoksanherlie/druido-cli/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, os.Args[1:], cli.DefaultIOStreams())
	stop()
	os.Exit(code)
}
