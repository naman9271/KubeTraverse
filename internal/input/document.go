package input

import (
	"context"
	"io"
	"io/fs"
	"os"

	"github.com/naman9271/kubetraverse/internal/evidence"
)

func ReadDocument(ctx context.Context, path string) (map[string]any, error) {
	display := displayRoot(path)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fail(display, -1, 0, "cannot read file: %s", reason(err))
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, fail(display, -1, 0, "file is a symbolic link; pass the resolved path instead")
	}
	if !info.Mode().IsRegular() {
		return nil, fail(display, -1, 0, "not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fail(display, -1, 0, "cannot read file: %s", reason(err))
	}
	defer func() { _ = file.Close() }()
	limits := DefaultLimits()
	limits.MaxFileBytes = 64 << 20
	raw, err := io.ReadAll(io.LimitReader(file, limits.MaxFileBytes+1))
	if err != nil {
		return nil, fail(display, -1, 0, "read failed")
	}
	if int64(len(raw)) > limits.MaxFileBytes {
		return nil, fail(display, -1, 0, "file exceeds the limit of %d bytes", limits.MaxFileBytes)
	}
	return ParseDocument(ctx, display, raw, formatFor(path), limits)
}

func ParseDocument(ctx context.Context, name string, raw []byte, format string, limits Limits) (map[string]any, error) {
	if format == "" {
		format = "auto"
	}
	p := &parser{path: evidence.SafeText(name), limits: limits}
	docs, _, err := p.parse(ctx, raw, format)
	if err != nil {
		return nil, err
	}
	if len(docs) != 1 {
		return nil, fail(name, -1, 0, "expected exactly one document, found %d", len(docs))
	}
	body, ok := docs[0].value.(map[string]any)
	if !ok {
		return nil, fail(name, 0, docs[0].line, "document is not an object")
	}
	return body, nil
}
