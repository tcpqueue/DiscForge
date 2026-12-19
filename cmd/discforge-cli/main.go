package main

import (
	"discforge/internal/cli"
	"os"
)

func main() {
	code, handled := cli.Run(os.Args[1:], os.Stdout, os.Stderr)
	if !handled {
		cli.Run([]string{"--help"}, os.Stdout, os.Stderr)
		code = 2
	}
	os.Exit(code)
}
