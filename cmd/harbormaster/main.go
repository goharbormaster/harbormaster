package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/goharbormaster/harbormaster/internal/cmd"
)

func main() {
	if err := cmd.Execute(os.Args[1:]); err != nil {
		var ec interface{ ExitCode() int }
		if errors.As(err, &ec) {
			if msg := err.Error(); msg != "" && !errors.Is(err, flag.ErrHelp) {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			}
			os.Exit(ec.ExitCode())
		}
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		}
		os.Exit(1)
	}
}
