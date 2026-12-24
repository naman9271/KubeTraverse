package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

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
