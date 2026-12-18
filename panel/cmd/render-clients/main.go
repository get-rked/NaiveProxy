// Source-tree entry point for installer integration tests without an installed bridge.
package main

import (
	"errors"
	"log"
	"naiveproxy-panel/internal/clientconfig"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) != 3 {
		return errors.New("expected plan, users and output directory")
	}
	return clientconfig.Render(args[0], args[1], args[2])
}
