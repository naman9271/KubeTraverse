package run_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/run"
)

func script(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
}

func bin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestOutput(t *testing.T) {
	dir := bin(t)
	t.Setenv("KT_SECRET", "canary")
	t.Setenv("KT_WANTED", "yes")
	script(t, dir, "kt-env", "env")
	script(t, dir, "kt-fail", "echo first >&2; echo last >&2; exit 3")
	script(t, dir, "kt-quiet", "exit 4")
	script(t, dir, "kt-big", "head -c 5000 /dev/zero")
	script(t, dir, "kt-slow", "exec sleep 30")
	p := func(name string) *run.Program {
		p, err := run.Find(name, "KT_WANTED")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ctx := context.Background()
	out, err := p("kt-env").With("EXTRA=1").Output(ctx, nil, 1<<16)
	if err != nil || strings.Contains(string(out), "canary") || !strings.Contains(string(out), "KT_WANTED=yes") || !strings.Contains(string(out), "EXTRA=1") {
		t.Errorf("environment: %v\n%s", err, out)
	}
	var exit *run.ExitError
	if _, err := p("kt-fail").Output(ctx, nil, 1<<10); !errors.As(err, &exit) || exit.Code != 3 || exit.Error() != "kt-fail failed: last" {
		t.Errorf("failure: %v", err)
	}
	if _, err := p("kt-quiet").Output(ctx, nil, 1<<10); err == nil || !strings.Contains(err.Error(), "exit code 4") {
		t.Errorf("silent failure: %v", err)
	}
	if _, err := p("kt-big").Output(ctx, nil, 100); err == nil || !strings.Contains(err.Error(), "larger than 100 bytes") {
		t.Errorf("large output: %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := p("kt-slow").Output(short, nil, 100); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", err)
	}
	if _, err := run.Find("kt-does-not-exist"); err == nil {
		t.Error("a missing program is not reported")
	}
}

func git(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func save(t *testing.T, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRepository(t *testing.T) {
	t.Chdir(t.TempDir())
	git(t, "init", "-q")
	save(t, "app/a.yaml", "a: 1\n")
	save(t, "app/sub/b.yml", "b: 1")
	save(t, "app/readme.md", "text")
	save(t, ".github/workflows/ci.yaml", "on: push")
	save(t, "app/.hidden/c.yaml", "c: 1")
	save(t, "application/d.yaml", "d: 1")
	save(t, "with space/ä.yaml", "e: 1\n")
	if err := os.Symlink("/etc/passwd", "app/link.yaml"); err != nil {
		t.Fatal(err)
	}
	git(t, "add", ".")
	git(t, "commit", "-qm", "one")
	git(t, "tag", "v1")
	save(t, "app/a.yaml", "a: 2\n")
	git(t, "commit", "-qam", "two")

	r, err := run.OpenRepository()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, bad := range []string{"none", "--all", "main..v1", "", "v1:app/a.yaml", "$(id)", "-h"} {
		if _, err := r.Resolve(ctx, bad); err == nil {
			t.Errorf("the revision %q was accepted", bad)
		}
	}
	first, err := r.Resolve(ctx, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	if tag, _ := r.Resolve(ctx, "v1"); tag != first {
		t.Errorf("tag %q, commit %q", tag, first)
	}
	if all, _, err := r.Files(ctx, first, ".", input.DefaultLimits()); err != nil || len(all) != 4 {
		t.Errorf("the whole repository: %d files, %v", len(all), err)
	}
	files, skipped, err := r.Files(ctx, first, "./app/", input.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.Path+"="+string(f.Content))
	}
	if want := "app/a.yaml=a: 1\n|app/sub/b.yml=b: 1"; strings.Join(got, "|") != want {
		t.Errorf("want %q, got %q", want, got)
	}
	if len(skipped) != 1 || skipped[0].Path != "app/link.yaml" {
		t.Errorf("skipped %v", skipped)
	}
	if files, _, err = r.Files(ctx, first, "with space", input.DefaultLimits()); err != nil || len(files) != 1 || files[0].Path != "with space/ä.yaml" {
		t.Errorf("a name with a space: %v %v", files, err)
	}
	if files, _, err = r.Files(ctx, first, "missing", input.DefaultLimits()); err != nil || len(files) != 0 {
		t.Errorf("a missing directory: %v %v", files, err)
	}
	if files, _, err = r.Files(ctx, first, ".", input.DefaultLimits()); err != nil || len(files) != 4 {
		t.Errorf("the whole tree: %d files, %v", len(files), err)
	}
	for _, bad := range []string{"../x", "/etc", ".."} {
		if _, _, err := r.Files(ctx, first, bad, input.DefaultLimits()); err == nil {
			t.Errorf("the path %q was accepted", bad)
		}
	}
	for name, change := range map[string]func(*input.Limits){
		"file size":  func(l *input.Limits) { l.MaxFileBytes = 2 },
		"total size": func(l *input.Limits) { l.MaxTotalBytes = 6 },
		"files":      func(l *input.Limits) { l.MaxFiles = 1 },
	} {
		l := input.DefaultLimits()
		change(&l)
		if _, _, err := r.Files(ctx, first, "app", l); err == nil || !strings.Contains(err.Error(), "limit") {
			t.Errorf("%s: %v", name, err)
		}
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.Resolve(done, "HEAD"); !errors.Is(err, context.Canceled) {
		t.Errorf("want a cancellation, got %v", err)
	}
}

func TestCluster(t *testing.T) {
	dir := bin(t)
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("KUBECONFIG", "/shared/kubeconfig")
	script(t, dir, "kind", `echo "kind $* [$KUBECONFIG]" >> `+log+`
case "$1" in get) cat `+log+`.left 2>/dev/null; exit 0;; esac
`)
	t.Setenv("DOCKER_HOST", "")
	script(t, dir, "docker", `echo "docker $*" >> `+log+`; case "$1" in context) echo unix:///run/docker.sock;; *) cat;; esac`)
	ctx := context.Background()
	c, err := run.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	other, err := run.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name == other.Name || !strings.HasPrefix(c.Name, run.ClusterPrefix) || c.Context != "kind-"+c.Name {
		t.Errorf("names %q and %q", c.Name, other.Name)
	}
	if err := c.Create(ctx, "kindest/node:v1.37.0"); err != nil {
		t.Fatal(err)
	}
	if out, err := c.Kubectl(ctx, []byte("body"), 100, "get", "pods"); err != nil || string(out) != "body" {
		t.Errorf("kubectl: %q %v", out, err)
	}
	done, cancel := context.WithCancel(ctx)
	cancel()
	if err := c.Remove(done); err != nil {
		t.Errorf("a cancelled run must still remove its cluster: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(c.Kubeconfig)); !os.IsNotExist(err) {
		t.Errorf("the temporary directory is left: %v", err)
	}
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, part := range []string{"kind create cluster --name " + c.Name + " --kubeconfig " + c.Kubeconfig, "--image kindest/node:v1.37.0 []", "docker exec -i " + c.Name + "-control-plane kubectl", "kind delete cluster --name " + c.Name} {
		if !strings.Contains(text, part) {
			t.Errorf("missing %q in\n%s", part, text)
		}
	}
	if strings.Contains(text, "/shared/kubeconfig") {
		t.Error("the user's kubeconfig was passed on")
	}
	if !run.Active() {
		t.Error("the second cluster is still open")
	}
	if err := other.Create(ctx, ""); err != nil {
		t.Fatal(err)
	}
	save(t, log+".left", other.Name+"\nshared\n")
	if err := other.Remove(ctx); err == nil || !strings.Contains(err.Error(), "still exists") {
		t.Errorf("a cluster that stays is not reported: %v", err)
	}
	if raw, _ := os.ReadFile(log); strings.Count(string(raw), "delete cluster --name "+other.Name) != 3 {
		t.Errorf("the removal was not repeated:\n%s", raw)
	}
	if run.Active() {
		t.Error("no cluster is open anymore")
	}
	if err := other.Remove(ctx); err != nil {
		t.Errorf("a second removal: %v", err)
	}
	script(t, dir, "kind", `case "$1" in create) exit 0;; esac; echo broken >&2; exit 1`)
	third, err := run.Prepare(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := third.Create(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if err := third.Remove(ctx); err == nil || !strings.Contains(err.Error(), "broken") || !strings.Contains(err.Error(), third.Name) {
		t.Errorf("a failed removal is not reported: %v", err)
	}
	for _, host := range []string{"ssh://build", "tcp://192.0.2.1:2376"} {
		t.Setenv("DOCKER_HOST", host)
		_, err := run.Prepare(ctx)
		if err == nil || !strings.Contains(err.Error(), "local Docker engine") {
			t.Errorf("%s: %v", host, err)
		}
		if run.Active() {
			t.Errorf("a refused engine %s leaves a cluster open", host)
		}
	}
	if !run.ValidNodeImage("kindest/node:v1.37.0") || run.ValidNodeImage("--config=x") || run.ValidNodeImage("a b") {
		t.Error("node images are not checked")
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := run.Prepare(ctx); err == nil || !strings.Contains(err.Error(), `"kind"`) {
		t.Errorf("missing kind: %v", err)
	}
	if _, err := run.OpenRepository(); err == nil {
		t.Error("missing git is not reported")
	}
}
