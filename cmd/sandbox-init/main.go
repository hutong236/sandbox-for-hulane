package main

import (
	"os"

	"github.com/hutong236/sandbox-for-hulane/internal/executor/initproc"
)

func main() {
	os.Exit(initproc.Run(os.Args[1:], os.Stdout, os.Stderr))
}
