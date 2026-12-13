package main

import (
	"os"

	"github.com/hutong236/sandbox-for-hulane/internal/workspace/filehelper"
)

func main() {
	os.Exit(filehelper.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
