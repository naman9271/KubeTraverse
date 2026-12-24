package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/testkit"
)

func ruleCases(t *testing.T) map[string]map[string]bool {
	t.Helper()
	found := map[string]map[string]bool{}
	err := filepath.WalkDir(filepath.Join(testkit.Root(), "internal", "rules"), func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 3 {
				return true
			}
			if fn, ok := call.Fun.(*ast.SelectorExpr); !ok || fn.Sel.Name != "Run" {
				return true
			}
			id, ok := call.Args[1].(*ast.BasicLit)
			if !ok {
				return true
			}
			rule, err := strconv.Unquote(id.Value)
			if err != nil {
				return true
			}
			if found[rule] == nil {
				found[rule] = map[string]bool{}
			}
			ast.Inspect(call.Args[2], func(n ast.Node) bool {
				if field, ok := n.(*ast.KeyValueExpr); ok {
					key, isName := field.Key.(*ast.Ident)
					value, isText := field.Value.(*ast.BasicLit)
					if isName && isText && key.Name == "Want" {
						outcome, _, _ := strings.Cut(strings.Trim(value.Value, `"`), "/")
						found[rule][outcome] = true
					}
				}
				return true
			})
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestEveryRuleHasCasesForItsOutcomes(t *testing.T) {
	impossible := map[string]bool{
		"KT-ADM-003 fail":     true,
		"KT-EVID-002 fail":    true,
		"KT-STOR-007 pass":    true,
		"KT-STOR-007 unknown": true,
	}
	found := ruleCases(t)
	for _, rule := range catalog.All() {
		if rule.ID == "KT-EVID-001" {
			continue
		}
		if !found[rule.ID]["none"] {
			t.Errorf("%s has no case without findings", rule.ID)
		}
		for _, outcome := range []string{"pass", "fail", "unknown"} {
			if found[rule.ID][outcome] == impossible[rule.ID+" "+outcome] {
				t.Errorf("%s: the cases do not fit the outcome %s", rule.ID, outcome)
			}
			if found[rule.ID][outcome] && !strings.Contains(strings.ToLower(rule.Doc.Semantics), outcome) {
				t.Errorf("%s does not document when it returns %s", rule.ID, outcome)
			}
		}
	}
}
