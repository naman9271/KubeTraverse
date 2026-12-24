package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/naman9271/kubetraverse/internal/batch"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Canonicalization = "kubetraverse-canonical-json/v1"
	Algorithm        = "sha256"
)

func Canonical(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode canonical input: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return nil, fmt.Errorf("decode canonical input: %w", err)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(generic); err != nil {
		return nil, fmt.Errorf("encode canonical output: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

func Digest(v any) (string, error) {
	raw, err := Canonical(v)
	if err != nil {
		return "", err
	}
	return DigestBytes(raw), nil
}

func DigestList[T any](n int, item func(int) T) (string, error) {
	return digestList(nil, n, item, nil)
}

func ReportDigest(r *contract.Report) (string, error) {
	const mark = `"findings":[]`
	outer := *r
	outer.Findings = []contract.Finding{}
	frame, err := Canonical(&outer)
	if err != nil {
		return "", err
	}
	before, after, ok := bytes.Cut(frame, []byte(mark))
	if !ok || len(r.Findings) == 0 || bytes.Contains(after, []byte(mark)) {
		return Digest(r)
	}
	return digestList(append(before, `"findings":`...), len(r.Findings), func(i int) *contract.Finding { return &r.Findings[i] }, after)
}

func digestList[T any](before []byte, n int, item func(int) T, after []byte) (string, error) {
	type part struct {
		raw []byte
		err error
	}
	sum := sha256.New()
	sum.Write(before)
	sum.Write([]byte("["))
	first := true
	var failed error
	batch.Ordered(n, func(from, to int) part {
		var out []byte
		for i := from; i < to; i++ {
			raw, err := Canonical(item(i))
			if err != nil {
				return part{err: err}
			}
			if i > from {
				out = append(out, ',')
			}
			out = append(out, raw...)
		}
		return part{raw: out}
	}, func(p part) {
		if failed == nil {
			failed = p.err
		}
		if !first {
			sum.Write([]byte(","))
		}
		first = false
		sum.Write(p.raw)
	})
	sum.Write([]byte("]"))
	sum.Write(after)
	return Algorithm + ":" + hex.EncodeToString(sum.Sum(nil)), failed
}

func DigestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return Algorithm + ":" + hex.EncodeToString(sum[:])
}

func ProfileDigest(p *contract.Profile) (string, error) {
	c := *p
	c.Integrity = nil
	return Digest(&c)
}

func SealProfile(p *contract.Profile) error {
	digest, err := ProfileDigest(p)
	if err != nil {
		return err
	}
	p.Integrity = &contract.Integrity{Algorithm: Algorithm, Canonicalization: Canonicalization, Digest: digest}
	return nil
}
