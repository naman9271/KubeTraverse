package input

import (
	"fmt"
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type Limits struct {
	MaxFileBytes  int64
	MaxTotalBytes int64
	MaxFiles      int
	MaxObjects    int
	MaxDepth      int
	MaxAliases    int
	MaxNodes      int
}

func DefaultLimits() Limits {
	return Limits{
		MaxFileBytes:  10 << 20,
		MaxTotalBytes: 100 << 20,
		MaxFiles:      10_000,
		MaxObjects:    10_000,
		MaxDepth:      64,
		MaxAliases:    1_000,
		MaxNodes:      2_000_000,
	}
}

type Object struct {
	Key    contract.ResourceKey
	Scope  contract.Scope
	Origin contract.ResourceOrigin
	Body   map[string]any
	Raw    map[string]any

	generated bool
	lines     map[string]int32
}

func (o *Object) Canonical() contract.ResourceKey {
	k := o.Key
	k.Group = CanonicalGroup(k.Group, k.Kind)
	return k
}

func (o *Object) Generated() bool { return o.generated }

func (o *Object) Identity() string {
	return o.Canonical().Identity()
}

func (o *Object) Line(pointer string) int {
	for {
		if line, ok := o.lines[pointer]; ok {
			return int(line)
		}
		i := strings.LastIndexByte(pointer, '/')
		if i < 0 {
			return o.Origin.Line
		}
		pointer = pointer[:i]
	}
}

func (o *Object) Digest() (string, error) {
	return evidence.Digest(o.Body)
}

type Bundle struct {
	Objects        []*Object
	Files          []contract.InputFile
	EmptyDocuments int
	Skipped        []contract.SkippedItem
}

func (b *Bundle) Digest() (string, error) {
	type entry struct {
		Identity string `json:"identity"`
		Digest   string `json:"digest"`
	}
	entries := make([]entry, 0, len(b.Objects))
	for _, o := range b.Objects {
		d, err := o.Digest()
		if err != nil {
			return "", err
		}
		entries = append(entries, entry{Identity: o.Key.Group + "/" + o.Key.Version + "|" + o.Identity(), Digest: d})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Identity != entries[j].Identity {
			return entries[i].Identity < entries[j].Identity
		}
		return entries[i].Digest < entries[j].Digest
	})
	return evidence.Digest(entries)
}

type Diagnostic struct {
	Path     string
	Document int
	Line     int
	Message  string
}

func (d Diagnostic) String() string {
	var b strings.Builder
	b.WriteString(evidence.SafeText(d.Path))
	if d.Line > 0 {
		fmt.Fprintf(&b, ":%d", d.Line)
	}
	if d.Document >= 0 {
		fmt.Fprintf(&b, " (document %d)", d.Document)
	}
	b.WriteString(": ")
	b.WriteString(evidence.SafeText(d.Message))
	return b.String()
}

type Error struct {
	Diagnostics []Diagnostic
}

const maxShown = 50

func (e *Error) Error() string {
	shown := e.Diagnostics[:min(len(e.Diagnostics), maxShown)]
	lines := make([]string, len(shown), len(shown)+1)
	for i, d := range shown {
		lines[i] = d.String()
	}
	if more := len(e.Diagnostics) - len(shown); more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more problems", more))
	}
	return strings.Join(lines, "\n")
}

func fail(path string, document, line int, format string, args ...any) *Error {
	return &Error{Diagnostics: []Diagnostic{{Path: path, Document: document, Line: line, Message: fmt.Sprintf(format, args...)}}}
}
