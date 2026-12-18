// Command hrth is a local shared space where AI agents and humans exchange
// messages.
package main

import (
	"os"

	"github.com/hrth-app/hrth/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], cli.Env{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Getenv: os.Getenv,
	}))
}
