// Command gen builds the documentation site into docs/dist:
//
//	go run ./docs/gen
//
// The playground's gen builds the same pages into playground/dist/docs, with
// links that open the samples in the playground.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/ABDULRAIYAAN/nerve/docs"
)

func main() {
	dist := filepath.Join("docs", "dist")
	if err := docs.Build(dist, ""); err != nil {
		fmt.Fprintln(os.Stderr, "docs:", err)
		os.Exit(1)
	}
	fmt.Printf("docs built: open %s\n", filepath.Join(dist, "index.html"))
}
