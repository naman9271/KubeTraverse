package output_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func report(t *testing.T, objects int) *contract.Report {
	t.Helper()
	var b strings.Builder
	for i := range objects {
		b.WriteString("---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: \"c" + strconv.Itoa(i) + "\", namespace: demo}\nspec: {storageClassName: \"<gp2>&\", accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}\n")
	}
	return testkit.Assess(t, b.String(), assess.Options{Namespace: "demo"}, testkit.Profile(t))
}

func TestStreamedReportHasTheSameBytes(t *testing.T) {
	for _, n := range []int{1, 2, 700} {
		r := report(t, n)
		want, err := output.JSON(r)
		if err != nil {
			t.Fatal(err)
		}
		var got bytes.Buffer
		if err := output.Report(&got, r); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(want, got.Bytes()) {
			t.Errorf("%d objects: the streamed report differs", n)
		}
	}
	r := report(t, 1)
	r.Findings = []contract.Finding{}
	want, _ := output.JSON(r)
	var got bytes.Buffer
	if err := output.Report(&got, r); err != nil || !bytes.Equal(want, got.Bytes()) {
		t.Errorf("no findings: %v", err)
	}
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestFailuresLeaveNoFile(t *testing.T) {
	if err := output.Report(broken{}, report(t, 700)); err == nil {
		t.Error("a failed write is not reported")
	}
	if err := output.Write("", broken{}, []byte("x")); err == nil {
		t.Error("a failed write to standard output is not reported")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "out.json")
	if err := output.Write(path, nil, []byte("old")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != output.FileMode {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	if err := output.Stream(path, nil, func(w io.Writer) error {
		_, _ = w.Write([]byte("half"))
		return errors.New("stopped")
	}); err == nil {
		t.Error("a failed stream is not reported")
	}
	raw, _ := os.ReadFile(path)
	if left, _ := os.ReadDir(dir); string(raw) != "old" || len(left) != 1 {
		t.Errorf("content %q, files %v", raw, left)
	}
	if err := os.Symlink(path, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{filepath.Join(dir, "link"), dir, filepath.Join(dir, "none", "x")} {
		if output.Check(bad) == nil || output.Write(bad, nil, nil) == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	if _, err := output.JSON(func() {}); err == nil {
		t.Error("a value that cannot be encoded is not reported")
	}
}
