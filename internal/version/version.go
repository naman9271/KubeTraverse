package version

import (
	"regexp"
	"runtime/debug"
	"strings"

	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Name    = "kubetraverse"
	Ruleset = "0.1.0"

	development = "0.1.0-dev"
)

var (
	Version = development
	Commit  = "unknown"
	Date    = "unknown"
)

var released = regexp.MustCompile(`^v\d+\.\d+\.\d+(-(alpha|beta|rc)\.?\d+)?$`)

func init() {
	if Version != development {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && released.MatchString(info.Main.Version) {
		Version = strings.TrimPrefix(info.Main.Version, "v")
	}
}

func Tool() contract.ToolInfo {
	return contract.ToolInfo{Name: Name, Version: Version, RulesetVersion: Ruleset}
}
