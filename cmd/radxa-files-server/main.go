package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"radxa-files/internal/transfer"
)

func main() {
	rootPath := flag.String("root", "/srv/radxa-files", "Storage root on Radxa; mounted devices are accessible below this directory")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "radxa-files-server: SSH stdio server; run using the radxa-files client")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 0 || !filepath.IsAbs(*rootPath) {
		fmt.Fprintln(os.Stderr, "--root must be an absolute directory; unexpected positional arguments are not allowed")
		os.Exit(2)
	}
	root, err := os.OpenRoot(*rootPath)
	if err == nil {
		defer root.Close()
		err = transfer.Serve(root, os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
