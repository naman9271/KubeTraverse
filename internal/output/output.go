package output

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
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
	if path == "" {
		if _, err := stdout.Write(content); err != nil {
			return errors.New("writing to standard output failed")
		}
		return nil
	}
	if err := Check(path); err != nil {
		return err
	}
	return atomic(path, content)
}

func atomic(path string, content []byte) (err error) {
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
	if _, err = tmp.Write(content); err != nil {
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
