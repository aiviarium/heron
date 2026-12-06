// Command linkcheck reports the links of generated docs sites that lead nowhere.
package main

import (
	"fmt"
	"os"

	"github.com/aiviarium/heron/internal/tools/docs/linkcheck"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: linkcheck DIR...")
		os.Exit(2)
	}
	failed := false
	for _, dir := range os.Args[1:] {
		problems, err := linkcheck.Check(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		if len(problems) > 0 {
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}
