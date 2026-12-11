// Command configref writes the configuration reference (docs/configuration.md)
// to stdout. `just gen` runs it; `just gen-check` fails when the committed
// page differs from its output.
package main

import (
	"fmt"
	"os"

	"github.com/snopoke/gumption/internal/platform/config"
)

func main() {
	if err := config.WriteReference(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "configref:", err)
		os.Exit(1)
	}
}
