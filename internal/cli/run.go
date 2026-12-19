package cli

import (
	"discforge/internal/buildinfo"
	"fmt"
	"io"
	"strings"
)

const help = "用法  discforge [镜像文件] | --help | --version"

func Run(args []string, out, errOut io.Writer) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "--version", "-v":
		fmt.Fprintln(out, "DiscForge", buildinfo.Version)
	case "--help", "-h", "help":
		fmt.Fprintln(out, help)
	default:
		if !strings.HasPrefix(args[0], "-") && len(args) == 1 {
			return 0, false
		}
		fmt.Fprintln(errOut, help)
		return 2, true
	}
	return 0, true
}
