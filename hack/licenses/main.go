package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type module struct {
	Path    string
	Version string
	Dir     string
	Main    bool
}

func must(err error) {
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

func modules() []module {
	seen := map[string]module{}
	for _, target := range []string{"linux", "darwin"} {
		cmd := exec.CommandContext(context.Background(), "go", "list", "-deps", "-json=Module", "./cmd/kubetraverse")
		cmd.Env = append(os.Environ(), "GOOS="+target, "CGO_ENABLED=0")
		out, err := cmd.Output()
		must(err)
		dec := json.NewDecoder(bytes.NewReader(out))
		for {
			var p struct{ Module *module }
			err := dec.Decode(&p)
			if errors.Is(err, io.EOF) {
				break
			}
			must(err)
			if p.Module != nil && !p.Module.Main {
				seen[p.Module.Path] = *p.Module
			}
		}
	}
	out := make([]module, 0, len(seen))
	for _, m := range seen {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func texts(dir string) []string {
	var out []string
	for _, pattern := range []string{"LICENSE*", "LICENCE*", "COPYING*", "NOTICE*"} {
		found, err := filepath.Glob(filepath.Join(dir, pattern))
		must(err)
		out = append(out, found...)
	}
	sort.Strings(out)
	return out
}

func main() {
	var b bytes.Buffer
	b.WriteString("KubeTraverse binaries contain the following third-party modules.\nTheir licences and notices are reproduced below.\n\n")
	list := modules()
	goroot, err := exec.CommandContext(context.Background(), "go", "env", "GOROOT").Output()
	must(err)
	list = append(list, module{Path: "Go standard library and runtime", Version: strings.Fields(runtime.Version())[0], Dir: strings.TrimSpace(string(goroot))})
	for _, m := range list {
		fmt.Fprintf(&b, "  %s %s\n", m.Path, m.Version)
	}
	for _, m := range list {
		files := texts(m.Dir)
		if len(files) == 0 {
			must(fmt.Errorf("%s has no licence file", m.Path))
		}
		for _, f := range files {
			raw, err := os.ReadFile(f)
			must(err)
			fmt.Fprintf(&b, "\n%s\n%s %s, %s\n%s\n\n%s\n", strings.Repeat("=", 78), m.Path, m.Version, filepath.Base(f), strings.Repeat("=", 78), strings.TrimSpace(string(raw)))
		}
	}
	_, err = os.Stdout.Write(b.Bytes())
	must(err)
}
