package buildinfo

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var embedded string
var Version string

func init() {
	if Version == "" {
		Version = strings.TrimSpace(embedded)
	}
}
