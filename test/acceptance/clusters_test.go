package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func contexts(t *testing.T, servers map[string]string) string {
	t.Helper()
	var clusters, names []string
	for name, server := range servers {
		clusters = append(clusters, fmt.Sprintf("{name: %q, cluster: {server: %q}}", name, server))
		names = append(names, fmt.Sprintf("{name: %q, context: {cluster: %q, user: u}}", name, name))
	}
	return write(t, "kubeconfig", "apiVersion: v1\nkind: Config\nclusters: ["+strings.Join(clusters, ", ")+"]\ncontexts: ["+strings.Join(names, ", ")+"]\nusers: [{name: u, user: {token: canary-token}}]\n")
}

func storage(t *testing.T, class, driver string) *testkit.Server {
	t.Helper()
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{"v1": {"PersistentVolumeClaim"}, "storage.k8s.io/v1": {"StorageClass"}})
	s.Handle(classes, testkit.List(testkit.Named(class, map[string]any{"provisioner": driver})))
	return s
}

func TestMatrixReadsLiveContexts(t *testing.T) {
	app := write(t, "app.yaml", claim(", storageClassName: fast"))
	good, bad := storage(t, "fast", "rancher.io/local-path"), storage(t, "slow", "rancher.io/local-path")
	config := contexts(t, map[string]string{"Team/One": good.URL, "team-one": bad.URL, "gone": "http://127.0.0.1:1"})
	args := []string{"matrix", app, "--namespace", "demo", "--kubeconfig", config, "--context", "Team/One", "--context", "team-one"}
	r := run("", append(args, "--output", "json")...)
	m := conforms(t, contract.KindMatrix, r, cli.ExitPolicy)
	blockers := map[string]float64{}
	for _, item := range m["targets"].([]any) {
		one := item.(map[string]any)
		blockers[one["name"].(string)], _ = one["blockedResources"].(float64)
	}
	if len(blockers) != 2 || blockers["Team/One"] != 0 || blockers["team-one"] == 0 {
		t.Errorf("blockers %v", blockers)
	}
	for _, s := range []*testkit.Server{good, bad} {
		if got := methods(s); len(got) != 1 || got["GET"] == 0 {
			t.Errorf("methods %v", got)
		}
	}
	r = run("", append(args, "--context", "gone", "--context", "unknown", "--fail-on", "never")...)
	contains(t, r.stdout, "Team/One", "team-one", "gone", "unknown", "NOT ASSESSED")
	if r.code != cli.ExitOperational || strings.Contains(r.all(), "canary-token") {
		t.Errorf("exit %d: %s", r.code, r.all())
	}
	r = run("", "matrix", app, "--kubeconfig", config, "--context", "gone")
	contains(t, r.stderr, "no target is available", "gone")
	if r.code != cli.ExitOperational {
		t.Errorf("exit %d", r.code)
	}
}

func TestMonitorReadsALiveCluster(t *testing.T) {
	s := storage(t, "fast", "rancher.io/local-path")
	args := []string{"monitor", "--input", write(t, "app.yaml", claim(", storageClassName: fast")), "--namespace", "demo", "--context", "test", "--kubeconfig", s.Kubeconfig(t), "--state", filepath.Join(t.TempDir(), "state.json")}
	if r := run("", args...); r.code != cli.ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.all())
	}
	contains(t, run("", args...).stderr, "Nothing changed")
	s.Handle(classes, testkit.Forbidden())
	r := run("", append(args, "--output", "json")...)
	body := conforms(t, contract.KindDrift, r, cli.ExitOK)
	if body["resolved"].(float64) != 0 {
		t.Errorf("a refused list counts as resolved: %v", body)
	}
	contains(t, r.stdout, "KT-STOR-001", "unknown")
	s.Handle(classes, testkit.List())
	if r := run("", args...); r.code != cli.ExitPolicy {
		t.Errorf("a removed class gives exit %d: %s", r.code, r.all())
	}
}

func program(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
}

const (
	pause   = "registry.k8s.io/pause:3.10"
	running = `{"metadata":{"uid":"u"},"status":{"phase":"Running","conditions":[{"type":"Ready","status":"True"}]}}`
	stuck   = `{"metadata":{"uid":"u"},"status":{"phase":"Pending"}}`
)

func TestSandboxUsesOnlyItsOwnCluster(t *testing.T) {
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{"v1": {"Pod"}})
	t.Setenv("DOCKER_HOST", "")
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	kind := `echo "kind $*" >> ` + log + `
[ "$1" = create ] || exit 0
while [ $# -gt 0 ]; do
  case $1 in --name) name=$2;; --kubeconfig) config=$2;; esac
  shift
done
sed "s/name: test/name: kind-$name/" ` + s.Kubeconfig(t) + ` > "$config"`
	docker := func(state string) string {
		return `echo "docker $*" >> ` + log + `
case "$*" in
  *"context inspect"*) echo unix:///run/docker.sock;;
  *" events "*|*"get events"*) echo '{"items":[]}';;
  *" get "*) echo '` + state + `';;
  *) cat > /dev/null;;
esac`
	}
	program(t, bin, "kind", kind)
	program(t, bin, "docker", docker(running))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	app := write(t, "app.yaml", "apiVersion: v1\nkind: Pod\nmetadata: {name: web}\nspec: {containers: [{name: a, image: '"+pause+"', env: [{name: P, value: canary-value}]}]}\n")
	out := filepath.Join(t.TempDir(), "evidence.json")
	args := []string{"sandbox", "test", app, "--create-cluster", "--allow-image", pause, "--wait", "1s"}
	r := run("", append(args, "--evidence-out", out, "--output", "json")...)
	body := conforms(t, contract.KindSandbox, r, cli.ExitOK)
	if body["removed"] != true || body["failed"].(float64) != 0 {
		t.Errorf("%v", body)
	}
	calls := string(mustRead(t, log))
	contains(t, calls, "kind create cluster", "kind delete cluster")
	if strings.Contains(r.all()+calls+string(mustRead(t, out)), "canary") {
		t.Error("a value of the manifest was printed or passed as an argument")
	}
	profile := collected(t, s)
	contains(t, run("", "assess", "--input", app, "--namespace", "sandbox", "--target", profile, "--evidence", out, "--output", "json").stdout, "KT-EVID-003")

	program(t, bin, "docker", docker(stuck))
	r = run("", args...)
	contains(t, r.stdout, "The sandbox cluster was removed.")
	if r.code != cli.ExitPolicy {
		t.Errorf("a stuck pod gives exit %d: %s", r.code, r.all())
	}
	program(t, bin, "kind", "echo \"kind $*\" >> "+log+"; echo no space left >&2; exit 1")
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	if r = run("", args...); r.code != cli.ExitOperational {
		t.Errorf("a failed creation gives exit %d: %s", r.code, r.all())
	}
	contains(t, string(mustRead(t, log)), "kind delete cluster")
}
