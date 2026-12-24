package acceptance

import (
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var (
	resultRow    = regexp.MustCompile(`(?m)^\| ([a-z0-9-]+) \| (KT-[A-Z]+-\d+) \| ([a-z]+/[a-z]+) \|$`)
	targetsNamed = regexp.MustCompile("`([a-z0-9-]+)`")
	targetsLine  = regexp.MustCompile(`(?m)^Targets checked: .*$`)
)

func TestFixtureDocumentationMatchesResults(t *testing.T) {
	profiles := map[string]string{
		"kind":           recorded("kind-1.37"),
		"k3s":            recorded("k3s-1.37"),
		"kind-forbidden": recorded("kind-1.37-forbidden"),
		"example-cloud":  testkit.Path("profiles", "examples", "cloud.json"),
	}
	for _, name := range []string{"stateless", "stateful", "ingress", "custom-controller", "identity", "restricted-namespace", "partial-access"} {
		readme := string(mustRead(t, filepath.Join(filepath.Dir(fixture(name)), "README.md")))
		var want, got []string
		for _, m := range resultRow.FindAllStringSubmatch(readme, -1) {
			want = append(want, m[1]+" "+m[2]+" "+m[3])
		}
		targets := targetsNamed.FindAllStringSubmatch(targetsLine.FindString(readme), -1)
		if len(targets) == 0 {
			t.Fatalf("%s names no targets", name)
		}
		for _, target := range targets {
			r := run("", "assess", "--input", fixture(name), "--target", profiles[target[1]], "--output", "json", "--fail-on", "never")
			for _, f := range decode(t, r).Findings {
				if f.Outcome != contract.OutcomePass {
					got = append(got, f.TargetProfile+" "+f.RuleID+" "+testkit.Verdict(f))
				}
			}
		}
		slices.Sort(want)
		slices.Sort(got)
		if want, got = slices.Compact(want), slices.Compact(got); !slices.Equal(want, got) {
			t.Errorf("%s\n  README: %v\n  actual: %v", name, want, got)
		}
	}
}
