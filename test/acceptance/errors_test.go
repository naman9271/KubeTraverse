package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/testkit"
)

func TestEveryCommandRejectsBadInput(t *testing.T) {
	app, profile := write(t, "app.yaml", cloudApp), target(t)
	report, change := reportFile(t, app, profile), write(t, "change.yaml", cloudChange)
	bundle := filepath.Join(t.TempDir(), "passport.json")
	if r := run("", "passport", "create", "--input", app, "--target", profile, "--subject", "demo", "--out", bundle); r.code != cli.ExitPolicy {
		t.Fatal(r.all())
	}
	broken, absent := write(t, "broken.yaml", "a: b: c\n"), filepath.Join(t.TempDir(), "absent")
	state := filepath.Join(t.TempDir(), "state.json")
	kubeconfig := testkit.NewServer(t).Kubeconfig(t)
	live := []string{"--context", "test", "--kubeconfig", kubeconfig}
	valid := map[string][]string{
		"simulate":         {"simulate", "--input", app, "--target", profile, "--patch", change},
		"remediate":        {"remediate", "--report", report, "--input", app, "--target", profile},
		"matrix":           {"matrix", app, "--target", profile},
		"impact":           {"impact", "--input", app, "--dependency", "storageclass/gp2"},
		"graph":            {"graph", "--input", app},
		"plan":             {"plan", "--input", app, "--target", profile},
		"scan":             {"scan", app},
		"badge":            {"badge", "--report", report, "--out", filepath.Join(t.TempDir(), "badge.svg")},
		"passport create":  {"passport", "create", "--subject", "demo", "--input", app, "--target", profile, "--out", filepath.Join(t.TempDir(), "new.json")},
		"passport verify":  {"passport", "verify", bundle},
		"passport inspect": {"passport", "inspect", bundle},
		"passport diff":    {"passport", "diff", "--before", bundle, "--after", bundle},
		"monitor":          {"monitor", "--input", app, "--target", profile, "--state", state},
		"drift":            {"drift", "--base-input", app, "--head-input", app, "--target", profile},
		"diff":             {"diff", "--baseline", report, "--current", report},
		"assess":           {"assess", "--input", app, "--target", profile},
		"compare":          {"compare", "--before", profile, "--after", profile},
		"live matrix":      append([]string{"matrix", app}, live...),
		"live monitor":     append([]string{"monitor", "--input", app, "--state", state}, live...),
	}
	for name, args := range valid {
		t.Run(name, func(t *testing.T) {
			r := run("", args...)
			if r.code != cli.ExitOK && r.code != cli.ExitPolicy {
				t.Fatalf("the valid form gives exit %d: %s", r.code, r.all())
			}
			check := func(why string, args []string, codes ...int) {
				t.Helper()
				r := run("", args...)
				for _, c := range codes {
					if r.code == c {
						if strings.TrimSpace(r.stderr) == "" {
							t.Errorf("%s: no message", why)
						}
						return
					}
				}
				t.Errorf("%s: exit %d, wanted %v: %s", why, r.code, codes, r.all())
			}
			for i, a := range args {
				if a != app && a != profile && a != report && a != change && a != bundle {
					continue
				}
				for why, other := range map[string]string{"a missing file": absent, "a damaged file": broken} {
					changed := append([]string{}, args...)
					changed[i] = other
					codes := []int{cli.ExitInvalid}
					if args[0] == "matrix" && a == profile {
						codes = []int{cli.ExitOperational}
					}
					if args[1] == "verify" {
						codes = append(codes, cli.ExitPolicy)
					}
					check(why+" as argument "+args[max(i-1, 0)], changed, codes...)
				}
			}
			check("an unknown option", append(append([]string{}, args...), "--nonsense"), cli.ExitInvalid)
			check("an unknown format", append(append([]string{}, args...), "--output", "nonsense"), cli.ExitInvalid)
			check("an extra argument", append(append([]string{}, args...), "extra", "more"), cli.ExitInvalid)
			check("an unwritable report", append(append([]string{}, args...), "--out", filepath.Join(absent, "x", "report")), cli.ExitInvalid, cli.ExitOperational)
		})
	}
}

func TestSettingsAreChecked(t *testing.T) {
	app, profile := write(t, "app.yaml", cloudApp), target(t)
	for _, command := range [][]string{
		{"assess", "--input", app, "--target", profile},
		{"simulate", "--input", app, "--target", profile, "--patch", write(t, "change.yaml", cloudChange)},
		{"remediate", "--report", reportFile(t, app, profile), "--input", app, "--target", profile},
		{"matrix", app, "--target", profile},
		{"plan", "--input", app, "--target", profile},
		{"passport", "create", "--subject", "demo", "--input", app, "--target", profile, "--out", filepath.Join(t.TempDir(), "new.json")},
		{"monitor", "--input", app, "--target", profile, "--state", filepath.Join(t.TempDir(), "state.json")},
		{"drift", "--base-input", app, "--head-input", app, "--target", profile},
	} {
		for _, bad := range [][]string{
			{"--mode", "loose"},
			{"--fail-on", "info"},
			{"--unknown-policy", "ignore"},
			{"--mode", "strict", "--unknown-policy", "report"},
			{"--namespace", "Not_A_Name"},
			{"--max-evidence-age", "-1h"},
			{"--timeout", "-1s"},
			{"--config", app},
			{"--declarations", app},
			{"--evidence", app},
			{"--rules", app},
		} {
			if r := run("", append(append([]string{}, command...), bad...)...); r.code != cli.ExitInvalid || strings.TrimSpace(r.stderr) == "" {
				t.Errorf("%s with %v: exit %d, %q", command[0], bad, r.code, r.stderr)
			}
		}
	}
}

func TestOutputNeverReplacesAnInput(t *testing.T) {
	dir := t.TempDir()
	app, profile := filepath.Join(dir, "app.yaml"), target(t)
	const manifest = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n"
	if err := os.WriteFile(app, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string][]string{
		"the manifest":                {"assess", "--input", app, "--target", profile, "--out", app},
		"the manifest through a link": {"assess", "--input", app, "--target", profile, "--out", filepath.Join(link, "app.yaml")},
		"a file of the directory":     {"assess", "--input", dir, "--target", profile, "--out", app},
		"the profile":                 {"assess", "--input", app, "--target", profile, "--output", "json", "--out", profile},
		"a positional argument":       {"scan", app, "--out", app},
		"one file for two outputs":    {"monitor", "--input", app, "--target", profile, "--state", filepath.Join(dir, "s.json"), "--out", filepath.Join(dir, "s.json")},
	} {
		r := run("", args...)
		if r.code != 2 || !strings.Contains(r.stderr, "file") {
			t.Errorf("%s: exit code %d, %s", name, r.code, r.stderr)
		}
		if body, _ := os.ReadFile(app); string(body) != manifest {
			t.Fatalf("%s: the manifest was replaced", name)
		}
	}
	report := filepath.Join(dir, "report.txt")
	for range 2 {
		if r := run("", "assess", "--input", app, "--target", profile, "--out", report); r.code != 0 {
			t.Errorf("a separate file: exit code %d, %s", r.code, r.stderr)
		}
	}
}
