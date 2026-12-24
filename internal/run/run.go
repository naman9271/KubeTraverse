package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/naman9271/kubetraverse/internal/evidence"
)

const maxStderr = 64 << 10

type limited struct {
	b    bytes.Buffer
	max  int
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	room := l.max - l.b.Len()
	if len(p) > room {
		l.over = true
		l.b.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return l.b.Write(p)
}

type Program struct {
	Name string
	path string
	env  []string
}

func Find(name string, env ...string) (*Program, error) {
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return nil, fmt.Errorf("the program %q is needed and was not found in PATH", name)
	}
	p := &Program{Name: name, path: path, env: []string{"LC_ALL=C"}}
	for _, key := range append([]string{"PATH", "HOME", "TMPDIR"}, env...) {
		if v, ok := os.LookupEnv(key); ok {
			p.env = append(p.env, key+"="+v)
		}
	}
	return p, nil
}

func (p *Program) With(env ...string) *Program {
	c := *p
	c.env = append(append([]string{}, p.env...), env...)
	return &c
}

type ExitError struct {
	Program string
	Code    int
	Stderr  string
}

func (e *ExitError) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("%s failed with exit code %d", e.Program, e.Code)
	}
	return fmt.Sprintf("%s failed: %s", e.Program, e.Stderr)
}

func (p *Program) Output(ctx context.Context, stdin io.Reader, limit int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, p.path, args...)
	cmd.Env = p.env
	cmd.Stdin = stdin
	cmd.WaitDelay = 5 * time.Second
	isolate(cmd)
	stdout, stderr := &limited{max: limit}, &limited{max: maxStderr}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return stdout.b.Bytes(), &ExitError{Program: p.Name, Code: exit.ExitCode(), Stderr: evidence.SafeText(last(stderr.b.Bytes()))}
	}
	if err != nil {
		return nil, fmt.Errorf("%s could not be started", p.Name)
	}
	if stdout.over {
		return nil, fmt.Errorf("the output of %s is larger than %d bytes", p.Name, limit)
	}
	return stdout.b.Bytes(), nil
}

func last(raw []byte) string {
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	return string(bytes.TrimSpace(lines[len(lines)-1]))
}
