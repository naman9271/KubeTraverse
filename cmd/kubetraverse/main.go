package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/naman9271/kubetraverse/internal/cli"
)

const interrupted = 130

func main() { os.Exit(run()) }

func run() int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		<-signals
		cancel()
		for range signals {
			if !cli.Busy() {
				os.Exit(interrupted)
			}
			_, _ = os.Stderr.WriteString("Still removing the disposable cluster. Please wait.\n")
		}
	}()
	app := &cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	return app.Run(ctx, os.Args[1:])
}
