package main

import (
	"fmt"
	"os"

	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
)

func main() {
	if _, err := os.Stdout.Write(report.Catalogue(catalog.All())); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "ruledocs:", err)
		os.Exit(1)
	}
}
