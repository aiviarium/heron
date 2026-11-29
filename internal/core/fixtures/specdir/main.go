// Command specdir prints the folder of the spec package the repository
// reads: $HERON_SPECS_DIR, or the one installed under .heron/packages/.
// With -docs, the folder of its docs package, the site's tree.
//
//	go run ./internal/core/fixtures/specdir [-root DIR] [-docs]
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/aiviarium/heron/internal/core/fixtures"
)

func main() {
	root := flag.String("root", ".", "repository root")
	docs := flag.Bool("docs", false, "print the docs package's folder")
	flag.Parse()
	dir := fixtures.SpecDir
	if *docs {
		dir = fixtures.DocsDir
	}
	d, err := dir(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(d)
}
