package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
)

func main() {
	root := flag.String("root", "", "explicit repository root")
	platform := flag.String("platform", "", "selected release platform")
	operation := flag.String("operation", "", "requested platform operation")
	flag.Parse()
	if flag.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected positional arguments")
		os.Exit(2)
	}
	code, err := dispatch.Invoke(*root, *platform, *operation, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}
