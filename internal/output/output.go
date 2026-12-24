package output

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/naman9271/kubetraverse/pkg/contract"
)

const FileMode = 0o600

func JSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode output: %w", err)
	}
	return b.Bytes(), nil
}

func Check(path string) error {
	if path == "" {
		return nil
	}
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("the output path exists and is not a regular file")
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errors.New("the output path is not accessible")
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil || !dir.IsDir() {
		return errors.New("the output directory does not exist")
	}
	return nil
}

func Write(path string, stdout io.Writer, content []byte) error {
	return Stream(path, stdout, func(w io.Writer) error {
		_, err := w.Write(content)
		return err
	})
}

func Stream(path string, stdout io.Writer, write func(io.Writer) error) error {
	if path == "" {
		if err := write(stdout); err != nil {
			return errors.New("writing to standard output failed")
		}
		return nil
	}
	if err := Check(path); err != nil {
		return err
	}
	return atomic(path, write)
}

const listMark = "\n  \"findings\": []"

func Report(w io.Writer, r *contract.Report) error {
	outer := *r
	outer.Findings = []contract.Finding{}
	frame, err := JSON(&outer)
	if err != nil {
		return err
	}
	before, after, ok := bytes.Cut(frame, []byte(listMark))
	if !ok || len(r.Findings) == 0 {
		content, err := JSON(r)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	b := bufio.NewWriterSize(w, 1<<16)
	_, _ = b.Write(before)
	_, _ = b.WriteString("\n  \"findings\": [\n    ")
	enc := json.NewEncoder(&trimmed{b})
	enc.SetEscapeHTML(false)
	enc.SetIndent("    ", "  ")
	for i := range r.Findings {
		if i > 0 {
			_, _ = b.WriteString(",\n    ")
		}
		if err := enc.Encode(&r.Findings[i]); err != nil {
			return fmt.Errorf("encode output: %w", err)
		}
	}
	_, _ = b.WriteString("\n  ]")
	_, _ = b.Write(after)
	return b.Flush()
}

type trimmed struct{ w io.Writer }

func (t *trimmed) Write(p []byte) (int, error) {
	_, err := t.w.Write(bytes.TrimSuffix(p, []byte("\n")))
	return len(p), err
}

func atomic(path string, write func(io.Writer) error) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".kubetraverse-*")
	if err != nil {
		return errors.New("creating a temporary file in the output directory failed")
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if err = tmp.Chmod(FileMode); err != nil {
		return errors.New("restricting output permissions failed")
	}
	if err = write(tmp); err != nil {
		return errors.New("writing the output file failed")
	}
	if err = tmp.Sync(); err != nil {
		return errors.New("flushing the output file failed")
	}
	if err = tmp.Close(); err != nil {
		return errors.New("closing the output file failed")
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return errors.New("replacing the output file failed")
	}
	return nil
}
