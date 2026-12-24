package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
)

const module = "github.com/naman9271/kubetraverse/"

func dependencies(t *testing.T, pkg string) map[string]bool {
	t.Helper()
	cmd := exec.Command("go", "list", "-deps", pkg)
	cmd.Dir = testkit.Root()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %s: %v", pkg, err)
	}
	deps := map[string]bool{}
	for _, line := range strings.Fields(string(out)) {
		deps[line] = true
	}
	return deps
}

func TestOfflinePackagesCannotReachANetworkOrRunPrograms(t *testing.T) {
	for _, pkg := range []string{"internal/input", "internal/graph", "internal/facts", "internal/rules/...", "internal/assess", "internal/profile", "internal/config", "internal/compare", "internal/report", "internal/evidence", "internal/output", "internal/schema", "internal/patch", "internal/simulate", "internal/remediate", "internal/impact", "internal/lockin", "internal/matrix", "internal/packs", "internal/plan", "internal/drift", "internal/passport", "internal/controllers", "internal/sandbox", "pkg/..."} {
		deps := dependencies(t, "./"+pkg)
		for dep := range deps {
			if dep == "net/http" || dep == "os/exec" || dep == "net/rpc" || dep == "plugin" || dep == "crypto/tls" || strings.HasPrefix(dep, "k8s.io/client-go") {
				t.Errorf("%s depends on %s", pkg, dep)
			}
		}
		for _, live := range []string{"internal/cluster", "internal/discovery", "internal/validate", "internal/safety", "internal/registry", "internal/run"} {
			if deps[module+live] {
				t.Errorf("%s depends on %s", pkg, live)
			}
		}
	}
}

func TestReleasedBinaryHasNoTestOrProviderCode(t *testing.T) {
	for dep := range dependencies(t, "./cmd/kubetraverse") {
		for _, banned := range []string{module + "internal/testkit", module + "test/", "k8s.io/pod-security-admission", "k8s.io/client-go/kubernetes", "k8s.io/client-go/kubernetes/typed/", "k8s.io/client-go/dynamic", "k8s.io/client-go/informers", "k8s.io/client-go/plugin", "testing", "helm.sh/", "sigs.k8s.io/kustomize"} {
			if dep == banned || strings.HasPrefix(dep, banned) && strings.HasSuffix(banned, "/") {
				t.Errorf("the binary contains %s", dep)
			}
		}
	}
}

func TestOnlyTheConnectionLayerBuildsClients(t *testing.T) {
	allowed := map[string]bool{"internal/cluster": true, "internal/discovery": true, "internal/safety": true, "internal/validate": true, "internal/registry": true, "internal/testkit": true}
	root := testkit.Root()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, i := range file.Imports {
			name := strings.Trim(i.Path.Value, `"`)
			if (name == "net/http" || strings.HasPrefix(name, "k8s.io/client-go")) && !allowed[filepath.ToSlash(rel)] && !strings.HasPrefix(filepath.ToSlash(rel), "hack/") {
				t.Errorf("%s imports %s", path, name)
			}
			if name == "os/exec" && filepath.ToSlash(rel) != "internal/run" && !strings.HasPrefix(filepath.ToSlash(rel), "hack/") {
				t.Errorf("%s runs programs", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
