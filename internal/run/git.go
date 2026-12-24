package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var (
	revisionPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./@{}^~+-]{0,254}$`)
	commitPattern   = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)
)

type Repository struct{ git *Program }

func OpenRepository() (*Repository, error) {
	p, err := Find("git", "XDG_CONFIG_HOME")
	if err != nil {
		return nil, err
	}
	return &Repository{git: p.With("GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_ALLOW_PROTOCOL=none", "GIT_LITERAL_PATHSPECS=1")}, nil
}

func (r *Repository) run(ctx context.Context, stdin string, limit int, args ...string) ([]byte, error) {
	return r.git.Output(ctx, strings.NewReader(stdin), limit, append([]string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
}

func (r *Repository) Resolve(ctx context.Context, revision string) (string, error) {
	if !revisionPattern.MatchString(revision) || strings.Contains(revision, "..") {
		return "", errors.New("the revision must be a commit, a tag or a branch name")
	}
	out, err := r.run(ctx, "", 1<<10, "rev-parse", "--verify", "--quiet", "--end-of-options", revision+"^{commit}")
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("the revision %q was not found; fetch it first, because a shallow checkout does not have it", evidence.SafeText(revision))
	}
	commit := strings.TrimSpace(string(out))
	if !commitPattern.MatchString(commit) {
		return "", errors.New("git returned an unexpected commit name")
	}
	return commit, nil
}

type entry struct {
	mode, kind, id, name string
	size                 int64
}

func parseTree(raw []byte) ([]entry, error) {
	var out []entry
	for _, line := range bytes.Split(raw, []byte{0}) {
		if len(line) == 0 {
			continue
		}
		head, name, ok := strings.Cut(string(line), "\t")
		fields := strings.Fields(head)
		if !ok || len(fields) != 4 || !commitPattern.MatchString(fields[2]) {
			return nil, errors.New("git returned an unexpected file list")
		}
		e := entry{mode: fields[0], kind: fields[1], id: fields[2], name: name}
		if e.kind == "blob" {
			size, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				return nil, errors.New("git returned an unexpected file size")
			}
			e.size = size
		}
		out = append(out, e)
	}
	return out, nil
}

func hidden(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") && part != "." && part != ".." {
			return true
		}
	}
	return false
}

func (r *Repository) Files(ctx context.Context, commit, location string, limits input.Limits) ([]input.File, []contract.SkippedItem, error) {
	clean := filepath.ToSlash(filepath.Clean(location))
	if filepath.IsAbs(location) || clean == ".." || strings.HasPrefix(clean, "../") {
		return nil, nil, errors.New("the input must be a relative path inside the current directory when a Git revision is read")
	}
	args := []string{"ls-tree", "-r", "-z", "--long", commit, "--"}
	if clean != "." {
		args = append(args, clean)
	}
	raw, err := r.run(ctx, "", 64<<20, args...)
	if err != nil {
		return nil, nil, err
	}
	entries, err := parseTree(raw)
	if err != nil {
		return nil, nil, err
	}
	var wanted []entry
	var skipped []contract.SkippedItem
	var total int64
	for _, e := range entries {
		rest := e.name
		if clean != "." {
			rest = strings.TrimPrefix(strings.TrimPrefix(e.name, clean), "/")
		}
		if hidden(rest) || e.name != clean && !input.ManifestName(e.name) {
			continue
		}
		if e.kind != "blob" || e.mode == "120000" {
			skipped = append(skipped, contract.SkippedItem{Path: evidence.SafeText(e.name), Source: "input", Reason: "not a regular file in this revision"})
			continue
		}
		if e.size > limits.MaxFileBytes {
			return nil, nil, fmt.Errorf("%s exceeds the limit of %d bytes", evidence.SafeText(e.name), limits.MaxFileBytes)
		}
		if total += e.size; total > limits.MaxTotalBytes {
			return nil, nil, fmt.Errorf("the manifests of the revision exceed the limit of %d bytes", limits.MaxTotalBytes)
		}
		if wanted = append(wanted, e); len(wanted) > limits.MaxFiles {
			return nil, nil, fmt.Errorf("the revision exceeds the limit of %d manifest files", limits.MaxFiles)
		}
	}
	if len(wanted) == 0 {
		return []input.File{}, skipped, nil
	}
	var ids strings.Builder
	for _, e := range wanted {
		ids.WriteString(e.id + "\n")
	}
	content, err := r.run(ctx, ids.String(), int(total)+len(wanted)*128, "cat-file", "--batch")
	if err != nil {
		return nil, nil, err
	}
	files := make([]input.File, 0, len(wanted))
	for _, e := range wanted {
		end := bytes.IndexByte(content, '\n')
		if end < 0 || string(content[:end]) != fmt.Sprintf("%s blob %d", e.id, e.size) || int64(len(content)-end-1) < e.size+1 {
			return nil, nil, fmt.Errorf("the content of %s is not available in this repository", evidence.SafeText(e.name))
		}
		body := content[end+1 : end+1+int(e.size)]
		files = append(files, input.File{Path: path.Clean(e.name), Content: body})
		content = content[end+2+int(e.size):]
	}
	return files, skipped, nil
}
