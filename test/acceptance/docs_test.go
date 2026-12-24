package acceptance

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/testkit"
)

func documents(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(testkit.Root(), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == "dist" || d.Name() == "golden") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(path, ".md") && d.Name() != "KubeTraverse_Project_Specification.md" {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRuleReferenceIsCurrent(t *testing.T) {
	if string(mustRead(t, testkit.Path("docs", "rules.md"))) != string(report.Catalogue(catalog.All())) {
		t.Error("docs/rules.md is out of date; run make docs")
	}
}

var (
	link    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	heading = regexp.MustCompile(`(?m)^#+ (.+)$`)
	fenced  = regexp.MustCompile("(?s)```.*?```")
	symbols = regexp.MustCompile(`[^\p{L}\p{N}\- _]`)
)

func anchors(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range heading.FindAllStringSubmatch(fenced.ReplaceAllString(text, ""), -1) {
		out[strings.ReplaceAll(symbols.ReplaceAllString(strings.ToLower(m[1]), ""), " ", "-")] = true
	}
	return out
}

func TestDocumentationLinks(t *testing.T) {
	for _, path := range documents(t) {
		text := string(mustRead(t, path))
		for _, m := range link.FindAllStringSubmatch(fenced.ReplaceAllString(text, ""), -1) {
			target, fragment, _ := strings.Cut(m[1], "#")
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			file := path
			if target != "" {
				file = filepath.Join(filepath.Dir(path), target)
				if _, err := os.Stat(file); err != nil {
					t.Errorf("%s links to %s, which does not exist", path, m[1])
					continue
				}
			}
			if fragment != "" && strings.HasSuffix(file, ".md") && !anchors(string(mustRead(t, file)))[fragment] {
				t.Errorf("%s links to a missing heading: %s", path, m[1])
			}
		}
	}
}

var command = regexp.MustCompile(`(?m)^(?:\$ )?kubetraverse ((?:[^\n\\]|\\\n)+)$`)

func TestDocumentedCommandsAreValid(t *testing.T) {
	for _, path := range documents(t) {
		if strings.Contains(path, "/research/") {
			continue
		}
		for _, block := range fenced.FindAllString(string(mustRead(t, path)), -1) {
			for _, m := range command.FindAllStringSubmatch(block, -1) {
				line := strings.ReplaceAll(m[1], "\\\n", " ")
				line, _, _ = strings.Cut(line, " |")
				line, _, _ = strings.Cut(line, " >")
				args := strings.Fields(line)
				names := []string{}
				for _, a := range args {
					if strings.HasPrefix(a, "-") {
						break
					}
					names = append(names, a)
				}
				for len(names) > 0 && run("", append(append([]string{}, names...), "--help")...).code != 0 {
					names = names[:len(names)-1]
				}
				usage := run("", append(append([]string{}, names...), "--help")...).stdout
				for _, a := range args {
					if flag, _, _ := strings.Cut(a, "="); strings.HasPrefix(flag, "--") && !strings.Contains(usage, flag+" ") && !strings.Contains(usage, flag+"\n") {
						t.Errorf("%s: %q has no flag %s", path, strings.Join(names, " "), flag)
					}
				}
			}
		}
	}
}

func TestReadmeOutputIsReal(t *testing.T) {
	text := string(mustRead(t, testkit.Path("README.md")))
	_, block, found := strings.Cut(text, "```console\n$ kubetraverse ")
	if !found {
		t.Fatal("the README has no sample output")
	}
	block, _, _ = strings.Cut(block, "```")
	line, want, _ := strings.Cut(block, "\n")
	t.Chdir(testkit.Root())
	contains(t, run("", strings.Fields(line)...).stdout, strings.TrimSpace(want))
}

func TestStoredComparisonOutputIsReal(t *testing.T) {
	text := string(mustRead(t, testkit.Path("docs", "research", "outputs", "kubetraverse.txt")))
	t.Chdir(testkit.Root())
	blocks := strings.Split(text, "$ kubetraverse ")[1:]
	if len(blocks) == 0 {
		t.Fatal("no commands are stored")
	}
	for _, block := range blocks {
		line, want, _ := strings.Cut(block, "\n")
		r := run("", strings.Fields(line)...)
		if got := fmt.Sprintf("%s%sexit %d", r.stdout, r.stderr, r.code); got != strings.TrimSpace(want) {
			t.Errorf("%s: the stored output is out of date", line)
		}
	}
}
