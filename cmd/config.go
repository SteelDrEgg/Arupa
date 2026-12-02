package main

import (
	"os"

	"arupa/internal/conf"
	"arupa/internal/errs"
)

// loadServerConfig loads the config file or terminates the process: the kernel
// refuses to start on an invalid configuration. It runs before the configured
// logger exists, so the error goes straight to stderr.
func loadServerConfig(path string) {
	if err := conf.LoadConfig(path); err != nil {
		exitWithError(err)
	}
}

// exitWithError prints err for the operator and exits with its kind's code.
func exitWithError(err error) {
	errs.Fprint(os.Stderr, err)
	os.Exit(errs.ExitCode(err))
}
