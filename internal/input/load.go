package input

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const StdinPath = "stdin"

type Options struct {
	Path      string
	Stdin     io.Reader
	Limits    Limits
	RetainRaw bool
	Files     []File
}

type File struct {
	Path    string
	Content []byte
}

type loader struct {
	opts   Options
	bundle *Bundle
	total  int64
	paths  int64
}

var (
	apiVersionPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?/)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	kindPattern       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
	dnsPattern        = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)
	dnsLabelPattern   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	generatePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,252}$`)
	segmentPattern    = regexp.MustCompile(`^[^/%\x00-\x20\x7f]{1,253}$`)
)

func Load(ctx context.Context, opts Options) (*Bundle, error) {
	if opts.Limits == (Limits{}) {
		opts.Limits = DefaultLimits()
	}
	l := &loader{opts: opts, bundle: &Bundle{}}
	if opts.Files != nil {
		return l.files(ctx)
	}
	if opts.Path == "-" {
		if opts.Stdin == nil {
			return nil, fail(StdinPath, -1, 0, "standard input is not available")
		}
		if err := l.read(ctx, StdinPath, opts.Stdin, "auto"); err != nil {
			return nil, err
		}
		return l.finish(StdinPath)
	}
	display := displayRoot(opts.Path)
	info, err := os.Lstat(opts.Path)
	if err != nil {
		return nil, fail(display, -1, 0, "cannot read input: %s", reason(err))
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, fail(display, -1, 0, "input is a symbolic link; pass the resolved path instead")
	case info.IsDir():
		if err := l.directory(ctx, opts.Path, display); err != nil {
			return nil, err
		}
	case info.Mode().IsRegular():
		file, err := os.Open(opts.Path)
		if err != nil {
			return nil, fail(display, -1, 0, "cannot read input: %s", reason(err))
		}
		defer func() { _ = file.Close() }()
		format := formatFor(opts.Path)
		if format == "" {
			format = "auto"
		}
		if err := l.read(ctx, display, file, format); err != nil {
			return nil, err
		}
	default:
		return nil, fail(display, -1, 0, "input is not a regular file or directory")
	}
	return l.finish(display)
}

func (l *loader) files(ctx context.Context) (*Bundle, error) {
	if len(l.opts.Files) > l.opts.Limits.MaxFiles {
		return nil, fail("input", -1, 0, "the input exceeds the limit of %d manifest files", l.opts.Limits.MaxFiles)
	}
	var problems []Diagnostic
	for _, f := range l.opts.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		format := formatFor(f.Path)
		if format == "" {
			format = "auto"
		}
		err := l.read(ctx, f.Path, bytes.NewReader(f.Content), format)
		var invalid *Error
		if errors.As(err, &invalid) {
			problems = append(problems, invalid.Diagnostics...)
		} else if err != nil {
			return nil, err
		}
	}
	if len(problems) > 0 {
		return nil, &Error{Diagnostics: problems}
	}
	return l.finish("input")
}

func ManifestName(name string) bool { return formatFor(name) != "" }

func (l *loader) finish(display string) (*Bundle, error) {
	if len(l.bundle.Objects) == 0 {
		return nil, fail(display, -1, 0, "no Kubernetes objects were found in the input")
	}
	return l.bundle, nil
}

func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return "unreadable"
}

func displayRoot(p string) string {
	clean := filepath.ToSlash(filepath.Clean(p))
	if filepath.IsAbs(p) || clean == ".." || strings.HasPrefix(clean, "../") {
		return path.Base(clean)
	}
	return clean
}

func formatFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".yaml", ".yml":
		return "yaml"
	case ".json":
		return "json"
	}
	return ""
}

func (l *loader) directory(ctx context.Context, dir, display string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fail(display, -1, 0, "cannot open directory: %s", reason(err))
	}
	defer func() { _ = root.Close() }()
	prefix := display
	if filepath.IsAbs(dir) || display == "." || strings.HasPrefix(filepath.ToSlash(filepath.Clean(dir)), "..") {
		prefix = ""
	}
	var files []string
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fail(path.Join(prefix, p), -1, 0, "cannot read directory entry: %s", reason(err))
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p == "." {
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			l.skip(path.Join(prefix, p), "symbolic links are not followed")
			return nil
		}
		if d.IsDir() || formatFor(name) == "" {
			return nil
		}
		if !d.Type().IsRegular() {
			l.skip(path.Join(prefix, p), "not a regular file")
			return nil
		}
		files = append(files, p)
		if len(files) > l.opts.Limits.MaxFiles {
			return fail(display, -1, 0, "directory exceeds the limit of %d manifest files", l.opts.Limits.MaxFiles)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	var problems []Diagnostic
	for _, p := range files {
		err := l.openInRoot(ctx, root, p, path.Join(prefix, p))
		var invalid *Error
		if errors.As(err, &invalid) {
			problems = append(problems, invalid.Diagnostics...)
			continue
		}
		if err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return &Error{Diagnostics: problems}
	}
	return nil
}

func (l *loader) skip(p, why string) {
	l.bundle.Skipped = append(l.bundle.Skipped, contract.SkippedItem{Path: evidence.SafeText(p), Source: "input", Reason: why})
}

func (l *loader) openInRoot(ctx context.Context, root *os.Root, name, display string) error {
	file, err := root.Open(name)
	if err != nil {
		return fail(display, -1, 0, "cannot read file: %s", reason(err))
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fail(display, -1, 0, "not a regular file")
	}
	return l.read(ctx, display, file, formatFor(name))
}

func (l *loader) read(ctx context.Context, display string, r io.Reader, format string) error {
	limit := l.opts.Limits.MaxFileBytes
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return fail(display, -1, 0, "read failed")
	}
	if int64(len(raw)) > limit {
		return fail(display, -1, 0, "file exceeds the limit of %d bytes", limit)
	}
	l.total += int64(len(raw))
	if l.total > l.opts.Limits.MaxTotalBytes {
		return fail(display, -1, 0, "input exceeds the aggregate limit of %d bytes", l.opts.Limits.MaxTotalBytes)
	}
	p := &parser{path: display, limits: l.opts.Limits, paths: l.paths, size: l.total}
	docs, empty, err := p.parse(ctx, raw, format)
	l.paths = p.paths
	if err != nil {
		return err
	}
	before := len(l.bundle.Objects)
	var problems []Diagnostic
	for _, d := range docs {
		if len(l.bundle.Objects) >= l.opts.Limits.MaxObjects {
			problems = append(problems, fail(display, d.index, d.line, "input exceeds the limit of %d objects", l.opts.Limits.MaxObjects).Diagnostics...)
			break
		}
		err := l.document(display, d)
		var invalid *Error
		if errors.As(err, &invalid) {
			problems = append(problems, invalid.Diagnostics...)
			continue
		}
		if err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return &Error{Diagnostics: problems}
	}
	l.bundle.EmptyDocuments += empty
	l.bundle.Files = append(l.bundle.Files, contract.InputFile{
		Path:           evidence.SafeText(display),
		Objects:        len(l.bundle.Objects) - before,
		EmptyDocuments: empty,
	})
	return nil
}

func (l *loader) document(display string, d document) error {
	body, ok := d.value.(map[string]any)
	if !ok {
		return fail(display, d.index, d.line, "document is not a Kubernetes object")
	}
	return l.object(display, d, body, "", "", "", 0)
}

func (l *loader) object(display string, d document, body map[string]any, item, inferredVersion, inferredKind string, depth int) error {
	line := d.line
	if at, ok := d.lines[item]; ok {
		line = int(at)
	}
	if depth > 4 {
		return fail(display, d.index, line, "lists are nested too deeply")
	}
	apiVersion, hasVersion := body["apiVersion"].(string)
	kind, hasKind := body["kind"].(string)
	if !hasVersion && inferredVersion != "" {
		apiVersion, hasVersion = inferredVersion, true
	}
	if !hasKind && inferredKind != "" {
		kind, hasKind = inferredKind, true
	}
	if (kind == "Kustomization" || kind == "Component") && (!hasVersion || strings.HasPrefix(apiVersion, "kustomize.config.k8s.io/")) {
		return fail(display, d.index, line, "Kustomize configuration must be rendered first, for example with kustomize build")
	}
	if !hasVersion || !hasKind {
		return fail(display, d.index, line, "document has no apiVersion and kind; render templates first and keep non-manifest YAML out of the input path")
	}
	if !apiVersionPattern.MatchString(apiVersion) {
		return fail(display, d.index, line, "apiVersion is not valid")
	}
	if !kindPattern.MatchString(kind) {
		return fail(display, d.index, line, "kind is not valid")
	}
	group, version := splitAPIVersion(apiVersion)
	if items, isList := body["items"].([]any); isList && strings.HasSuffix(kind, "List") {
		return l.list(display, d, items, item, apiVersion, kind, depth)
	}
	if kind == "List" && group == "" {
		if body["items"] == nil {
			return nil
		}
		return fail(display, d.index, line, "List items must be a sequence")
	}
	name, namespace, generated, err := l.names(display, d, line, group, kind, body)
	if err != nil {
		return err
	}
	if len(l.bundle.Objects) >= l.opts.Limits.MaxObjects {
		return fail(display, d.index, line, "input exceeds the limit of %d objects", l.opts.Limits.MaxObjects)
	}
	body["apiVersion"], body["kind"] = apiVersion, kind
	o := &Object{
		Key:       contract.ResourceKey{Group: group, Version: version, Kind: kind, Namespace: namespace, Name: name},
		Scope:     contract.ScopeUnknown,
		Origin:    originFor(evidence.SafeText(display), d, item, line),
		Body:      evidence.Sanitize(group, kind, body),
		generated: generated,
		lines:     relativeLines(d.lines, item),
	}
	if l.opts.RetainRaw {
		o.Raw = body
	}
	l.bundle.Objects = append(l.bundle.Objects, o)
	return nil
}

func relativeLines(lines map[string]int32, item string) map[string]int32 {
	if item == "" {
		return lines
	}
	out := map[string]int32{}
	prefix := item + "/"
	for k, v := range lines {
		if strings.HasPrefix(k, prefix) {
			out[k[len(item):]] = v
		}
	}
	return out
}

func (l *loader) list(display string, d document, items []any, item, apiVersion, kind string, depth int) error {
	inferredKind := strings.TrimSuffix(kind, "List")
	inferredVersion := apiVersion
	if inferredKind == "" {
		inferredVersion = ""
	}
	var problems []Diagnostic
	byItem := splitLines(d.lines, item+"/items", len(items))
	for i, raw := range items {
		at := item + "/items/" + strconv.Itoa(i)
		entry, ok := raw.(map[string]any)
		if !ok {
			problems = append(problems, fail(display, d.index, int(d.lines[at]), "list item is not a Kubernetes object").Diagnostics...)
			continue
		}
		scoped := d
		scoped.lines = byItem[i]
		err := l.object(display, scoped, entry, at, inferredVersion, inferredKind, depth+1)
		var invalid *Error
		if errors.As(err, &invalid) {
			problems = append(problems, invalid.Diagnostics...)
			continue
		}
		if err != nil {
			return err
		}
	}
	if len(problems) > 0 {
		return &Error{Diagnostics: problems}
	}
	return nil
}

func splitLines(lines map[string]int32, prefix string, n int) []map[string]int32 {
	out := make([]map[string]int32, n)
	for i := range out {
		out[i] = map[string]int32{}
	}
	prefix += "/"
	for k, v := range lines {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		head, _, _ := strings.Cut(rest, "/")
		if i, err := strconv.Atoi(head); err == nil && i < n {
			out[i][k] = v
		}
	}
	return out
}

func (l *loader) names(display string, d document, line int, group, kind string, body map[string]any) (name, namespace string, generated bool, err error) {
	meta, ok := body["metadata"].(map[string]any)
	if !ok {
		return "", "", false, fail(display, d.index, line, "%s has no metadata", kind)
	}
	if raw, present := meta["name"]; present && raw != nil {
		if name, ok = raw.(string); !ok {
			return "", "", false, fail(display, d.index, line, "%s has a metadata.name that is not a string; quote values such as yes, no, n or 123", kind)
		}
	}
	if name == "" {
		prefix, _ := meta["generateName"].(string)
		if prefix == "" {
			return "", "", false, fail(display, d.index, line, "%s has no metadata.name", kind)
		}
		if !generatePattern.MatchString(prefix) {
			return "", "", false, fail(display, d.index, line, "%s has an invalid metadata.generateName", kind)
		}
		name, generated = prefix+"*", true
	} else if !validName(group, kind, name) {
		return "", "", false, fail(display, d.index, line, "%s has an invalid metadata.name", kind)
	}
	if raw, present := meta["namespace"]; present && raw != nil {
		namespace, ok = raw.(string)
		if !ok || namespace != "" && !dnsLabelPattern.MatchString(namespace) {
			return "", "", false, fail(display, d.index, line, "%s has an invalid metadata.namespace", kind)
		}
	}
	return name, namespace, generated, nil
}

var colonNames = map[string]bool{"ClusterTrustBundle": true, "IPAddress": true}

func validName(group, kind, name string) bool {
	if name == "." || name == ".." {
		return false
	}
	if StaticScope(group, kind) != contract.ScopeUnknown && group != "rbac.authorization.k8s.io" {
		return dnsPattern.MatchString(name) || colonNames[kind] && segmentPattern.MatchString(name)
	}
	return segmentPattern.MatchString(name)
}

func (e *Error) Is(target error) bool {
	_, ok := target.(*Error)
	return ok
}

func (l Limits) Validate() error {
	if l.MaxFileBytes < 1 || l.MaxTotalBytes < 1 || l.MaxFiles < 1 || l.MaxObjects < 1 || l.MaxDepth < 1 || l.MaxAliases < 0 || l.MaxNodes < 1 {
		return fmt.Errorf("input limits must be positive")
	}
	return nil
}
