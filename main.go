package main

import (
	"fmt"
	"os"

	"github.com/noborus/sheetmemo/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "sheetmemo:", err)
		os.Exit(1)
	}
}
