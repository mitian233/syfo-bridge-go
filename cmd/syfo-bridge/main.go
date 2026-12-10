package main

import (
	"context"
	"os"

	"github.com/mitian233/syfo-bridge-go/internal/cli"
)

func main() {
	code := cli.Run(context.Background(), os.Args[1:], cli.IO{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	})
	os.Exit(code)
}
