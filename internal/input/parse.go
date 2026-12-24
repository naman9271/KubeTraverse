package input

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/naman9271/kubetraverse/pkg/contract"
)

type document struct {
	index    int
	line     int
	template string
	value    any
	lines    map[string]int32
}

type parser struct {
	path    string
	limits  Limits
	nodes   int
	aliases int
	paths   int64
	size    int64
}

const (
	maxKeyBytes     = 4096
	pathsPerByte    = 32
	minPathsBytes   = 16 << 20
	maxPathsBytes   = 512 << 20
	tooManyLongKeys = "the field paths of the document are too long in total"
)

func (p *parser) remember(lines map[string]int32, at string, line int) error {
	p.paths += int64(len(at))
	if p.paths > min(max(p.size*pathsPerByte, minPathsBytes), maxPathsBytes) {
		return problem(line, tooManyLongKeys)
	}
	lines[at] = int32(line)
	return nil
}

func (p *parser) below(pointer, key string, line int) (string, error) {
	if len(key) > maxKeyBytes {
		return "", problem(line, "a mapping key exceeds the limit of %d bytes", maxKeyBytes)
	}
	return pointer + "/" + Escape(key), nil
}

type parseError struct {
	line    int
	message string
}

func (e *parseError) Error() string { return e.message }

func problem(line int, format string, args ...any) error {
	return &parseError{line: line, message: fmt.Sprintf(format, args...)}
}

var (
	bom           = []byte{0xEF, 0xBB, 0xBF}
	yamlErrorLine = regexp.MustCompile(`^line (\d+): `)
	fieldName     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,62}$`)
	templateLine  = regexp.MustCompile(`(?m)^# Source: ([A-Za-z0-9._/-]{1,256})$`)
)

func (p *parser) parse(ctx context.Context, raw []byte, format string) ([]document, int, error) {
	if !utf8.Valid(raw) {
		return nil, 0, fail(p.path, -1, 0, "file is not valid UTF-8")
	}
	raw = bytes.TrimPrefix(raw, bom)
	p.size = max(p.size, int64(len(raw)))
	before := p.paths
	if format == "json" {
		return p.parseJSON(ctx, raw)
	}
	if format == "auto" && looksLikeJSON(raw) {
		docs, empty, err := p.parseJSON(ctx, raw)
		if err == nil {
			return docs, empty, nil
		}
		p.nodes, p.aliases, p.paths = 0, 0, before
		if yamlDocs, yamlEmpty, yamlErr := p.parseYAML(ctx, raw); yamlErr == nil {
			return yamlDocs, yamlEmpty, nil
		}
		return nil, 0, err
	}
	return p.parseYAML(ctx, raw)
}

func looksLikeJSON(raw []byte) bool {
	trimmed := bytes.TrimLeft(raw, " \t\r\n")
	return len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')
}

func (p *parser) wrap(doc int, err error) error {
	var own *parseError
	if errors.As(err, &own) {
		return fail(p.path, doc, own.line, "%s", own.message)
	}
	return fail(p.path, doc, 0, "%s", err)
}

func decodeNode(dec *yaml.Decoder, node *yaml.Node) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = problem(0, "YAML parser rejected the document")
		}
	}()
	return dec.Decode(node)
}

func (p *parser) parseYAML(ctx context.Context, raw []byte) ([]document, int, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var docs []document
	empty := 0
	for index := 0; ; index++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		var node yaml.Node
		err := decodeNode(dec, &node)
		if errors.Is(err, io.EOF) {
			return docs, empty, nil
		}
		if err != nil {
			return nil, 0, p.yamlError(index, err)
		}
		if node.Kind != yaml.DocumentNode || len(node.Content) == 0 || isNull(node.Content[0]) {
			empty++
			continue
		}
		root := node.Content[0]
		conv := &converter{parser: p, lines: map[string]int32{}, active: map[*yaml.Node]bool{}}
		value, err := conv.convert(root, "", 1)
		if err != nil {
			return nil, 0, p.wrap(index, err)
		}
		docs = append(docs, document{index: index, line: root.Line, template: templateSource(&node), value: value, lines: conv.lines})
	}
}

func templateSource(node *yaml.Node) string {
	candidates := []string{node.HeadComment}
	root := node.Content[0]
	candidates = append(candidates, root.HeadComment)
	if len(root.Content) > 0 {
		candidates = append(candidates, root.Content[0].HeadComment)
	}
	for _, c := range candidates {
		if m := templateLine.FindStringSubmatch(c); m != nil && !strings.Contains(m[1], "..") {
			return m[1]
		}
	}
	return ""
}

func (p *parser) yamlError(doc int, err error) error {
	var own *parseError
	if errors.As(err, &own) {
		return p.wrap(doc, err)
	}
	line := 0
	text := strings.TrimPrefix(err.Error(), "yaml: ")
	if m := yamlErrorLine.FindStringSubmatch(text); m != nil {
		line, _ = strconv.Atoi(m[1])
		text = text[len(m[0]):]
	}
	switch {
	case yamlMessages[text]:
		return fail(p.path, doc, line, "malformed YAML: %s", text)
	case strings.HasPrefix(text, "unknown anchor "):
		return fail(p.path, doc, line, "malformed YAML: reference to an unknown anchor; quote values that start with *")
	}
	return fail(p.path, doc, line, "malformed YAML")
}

var yamlMessages = map[string]bool{
	"block sequence entries are not allowed in this context":       true,
	"control characters are not allowed":                           true,
	"could not find expected ':'":                                  true,
	"could not find expected directive name":                       true,
	"did not find expected '!'":                                    true,
	"did not find expected ',' or ']'":                             true,
	"did not find expected ',' or '}'":                             true,
	"did not find expected '-' indicator":                          true,
	"did not find expected <document start>":                       true,
	"did not find expected alphabetic or numeric character":        true,
	"did not find expected comment or line break":                  true,
	"did not find expected digit or '.' character":                 true,
	"did not find expected hexdecimal number":                      true,
	"did not find expected key":                                    true,
	"did not find expected node content":                           true,
	"did not find expected tag URI":                                true,
	"did not find expected version number":                         true,
	"did not find expected whitespace":                             true,
	"did not find expected whitespace or line break":               true,
	"did not find the expected '>'":                                true,
	"did not find URI escaped octet":                               true,
	"document contains excessive aliasing":                         true,
	"found a tab character that violates indentation":              true,
	"found a tab character where an indentation space is expected": true,
	"found an indentation indicator equal to 0":                    true,
	"found character that cannot start any token":                  true,
	"found duplicate %TAG directive":                               true,
	"found duplicate %YAML directive":                              true,
	"found extremely long version number":                          true,
	"found incompatible YAML document":                             true,
	"found invalid Unicode character escape code":                  true,
	"found undefined tag handle":                                   true,
	"found unexpected document indicator":                          true,
	"found unexpected end of stream":                               true,
	"found unexpected non-alphabetical character":                  true,
	"found unknown directive name":                                 true,
	"found unknown escape character":                               true,
	"mapping keys are not allowed in this context":                 true,
	"mapping values are not allowed in this context":               true,
}

func duplicateKey(line int, pointer, key string) error {
	for _, segment := range strings.Split(pointer, "/") {
		if segment == "data" || segment == "stringData" || segment == "binaryData" {
			return problem(line, "duplicate mapping key")
		}
	}
	if !fieldName.MatchString(key) {
		return problem(line, "duplicate mapping key")
	}
	return problem(line, "duplicate mapping key %q", key)
}

func isNull(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}

type converter struct {
	parser *parser
	lines  map[string]int32
	active map[*yaml.Node]bool
}

func (c *converter) convert(n *yaml.Node, pointer string, depth int) (any, error) {
	c.parser.nodes++
	if c.parser.nodes > c.parser.limits.MaxNodes {
		return nil, problem(n.Line, "expanded document exceeds the limit of %d nodes", c.parser.limits.MaxNodes)
	}
	if depth > c.parser.limits.MaxDepth {
		return nil, problem(n.Line, "nesting exceeds the limit of %d levels", c.parser.limits.MaxDepth)
	}
	switch n.Kind {
	case yaml.AliasNode:
		return c.alias(n, pointer, depth)
	case yaml.ScalarNode:
		return scalar(n)
	case yaml.SequenceNode:
		if tag := n.ShortTag(); tag != "!!seq" {
			return nil, problem(n.Line, "unsupported YAML tag on a sequence")
		}
		out := make([]any, 0, len(n.Content))
		for i, item := range n.Content {
			at := pointer + "/" + strconv.Itoa(i)
			if err := c.parser.remember(c.lines, at, item.Line); err != nil {
				return nil, err
			}
			v, err := c.convert(item, at, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case yaml.MappingNode:
		if tag := n.ShortTag(); tag != "!!map" {
			return nil, problem(n.Line, "unsupported YAML tag on a mapping")
		}
		return c.mapping(n, pointer, depth)
	}
	return nil, problem(n.Line, "unsupported YAML node")
}

func (c *converter) alias(n *yaml.Node, pointer string, depth int) (any, error) {
	c.parser.aliases++
	if c.parser.aliases > c.parser.limits.MaxAliases {
		return nil, problem(n.Line, "alias expansion exceeds the limit of %d", c.parser.limits.MaxAliases)
	}
	if n.Alias == nil || c.active[n.Alias] {
		return nil, problem(n.Line, "alias refers to itself")
	}
	c.active[n.Alias] = true
	defer delete(c.active, n.Alias)
	return c.convert(n.Alias, pointer, depth)
}

func (c *converter) mapping(n *yaml.Node, pointer string, depth int) (any, error) {
	out := make(map[string]any, len(n.Content)/2)
	var merges []*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		keyNode, valueNode := n.Content[i], n.Content[i+1]
		if keyNode.Kind == yaml.ScalarNode && keyNode.ShortTag() == "!!merge" {
			merges = append(merges, valueNode)
			continue
		}
		key, err := c.key(keyNode)
		if err != nil {
			return nil, err
		}
		if _, dup := out[key]; dup {
			return nil, duplicateKey(keyNode.Line, pointer, key)
		}
		at, err := c.parser.below(pointer, key, keyNode.Line)
		if err != nil {
			return nil, err
		}
		if err := c.parser.remember(c.lines, at, keyNode.Line); err != nil {
			return nil, err
		}
		v, err := c.convert(valueNode, at, depth+1)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	for _, m := range merges {
		if err := c.merge(m, out, pointer, depth); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c *converter) merge(n *yaml.Node, out map[string]any, pointer string, depth int) error {
	sources := []*yaml.Node{n}
	if n.Kind == yaml.SequenceNode {
		sources = n.Content
	}
	for _, s := range sources {
		v, err := c.convert(s, pointer, depth)
		if err != nil {
			return err
		}
		m, ok := v.(map[string]any)
		if !ok {
			return problem(n.Line, "merge key requires a mapping")
		}
		for k, item := range m {
			if _, exists := out[k]; !exists {
				out[k] = item
			}
		}
	}
	return nil
}

func (c *converter) key(n *yaml.Node) (string, error) {
	if n.Kind == yaml.AliasNode {
		if n.Alias == nil || n.Alias.Kind != yaml.ScalarNode {
			return "", problem(n.Line, "mapping keys must be scalars")
		}
		n = n.Alias
	}
	if n.Kind != yaml.ScalarNode {
		return "", problem(n.Line, "mapping keys must be scalars")
	}
	v, err := scalar(n)
	if err != nil {
		return "", err
	}
	switch k := v.(type) {
	case string:
		return k, nil
	case bool:
		return strconv.FormatBool(k), nil
	case int64:
		return strconv.FormatInt(k, 10), nil
	case uint64:
		return strconv.FormatUint(k, 10), nil
	case float64:
		return strconv.FormatFloat(k, 'g', -1, 32), nil
	}
	return "", problem(n.Line, "mapping keys must not be null")
}

var legacyBooleans = map[string]bool{
	"y": true, "Y": true, "n": false, "N": false,
	"yes": true, "Yes": true, "YES": true, "on": true, "On": true, "ON": true,
	"no": false, "No": false, "NO": false, "off": false, "Off": false, "OFF": false,
}

func scalar(n *yaml.Node) (any, error) {
	switch n.ShortTag() {
	case "!!null":
		return nil, nil
	case "!!str", "!!timestamp":
		if n.Style == 0 {
			if b, ok := legacyBooleans[n.Value]; ok {
				return b, nil
			}
		}
		return n.Value, nil
	case "!!merge":
		return n.Value, nil
	case "!!bool":
		var b bool
		if err := n.Decode(&b); err != nil {
			return nil, problem(n.Line, "invalid boolean")
		}
		return b, nil
	case "!!int":
		if strings.HasPrefix(n.Value, "0o-") || strings.HasPrefix(n.Value, "0o+") {
			return n.Value, nil
		}
		var v any
		if err := n.Decode(&v); err != nil {
			return nil, problem(n.Line, "invalid integer")
		}
		switch i := v.(type) {
		case int:
			return int64(i), nil
		case int64:
			return i, nil
		case uint64:
			return i, nil
		case float64:
			return i, nil
		}
		return nil, problem(n.Line, "integer is out of range")
	case "!!float":
		var f float64
		if err := n.Decode(&f); err != nil {
			return nil, problem(n.Line, "invalid number")
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, problem(n.Line, "NaN and infinity cannot be represented in Kubernetes objects")
		}
		return f, nil
	case "!!binary":
		var s string
		if err := n.Decode(&s); err != nil {
			return nil, problem(n.Line, "invalid binary scalar")
		}
		return s, nil
	}
	return nil, problem(n.Line, "unsupported YAML tag")
}

func Escape(key string) string {
	if !strings.ContainsAny(key, "~/") {
		return key
	}
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

type jsonReader struct {
	parser *parser
	dec    *json.Decoder
	raw    []byte
	lines  map[string]int32
	offset int64
	line   int
}

func (p *parser) parseJSON(ctx context.Context, raw []byte) ([]document, int, error) {
	r := &jsonReader{parser: p, dec: json.NewDecoder(bytes.NewReader(raw)), raw: raw, line: 1}
	r.dec.UseNumber()
	var docs []document
	empty := 0
	for index := 0; ; index++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		tok, err := r.dec.Token()
		if errors.Is(err, io.EOF) {
			return docs, empty, nil
		}
		if err != nil {
			return nil, 0, p.wrap(index, r.syntax(err))
		}
		r.lines = map[string]int32{}
		line := r.at()
		value, err := r.value(tok, "", 1)
		if err != nil {
			return nil, 0, p.wrap(index, err)
		}
		if value == nil {
			empty++
			continue
		}
		docs = append(docs, document{index: index, line: line, value: value, lines: r.lines})
	}
}

func (r *jsonReader) at() int {
	next := min(r.dec.InputOffset(), int64(len(r.raw)))
	if next > r.offset {
		r.line += bytes.Count(r.raw[r.offset:next], []byte("\n"))
		r.offset = next
	}
	return r.line
}

func (r *jsonReader) syntax(err error) error {
	var own *parseError
	if errors.As(err, &own) {
		return err
	}
	line := r.at()
	var se *json.SyntaxError
	if errors.As(err, &se) && se.Offset > 0 && se.Offset <= int64(len(r.raw)) {
		line = 1 + bytes.Count(r.raw[:se.Offset], []byte("\n"))
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return problem(line, "malformed JSON: unexpected end of input")
	}
	return problem(line, "malformed JSON")
}

func (r *jsonReader) value(tok json.Token, pointer string, depth int) (any, error) {
	r.parser.nodes++
	if r.parser.nodes > r.parser.limits.MaxNodes {
		return nil, problem(r.at(), "document exceeds the limit of %d nodes", r.parser.limits.MaxNodes)
	}
	if depth > r.parser.limits.MaxDepth {
		return nil, problem(r.at(), "nesting exceeds the limit of %d levels", r.parser.limits.MaxDepth)
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			return r.object(pointer, depth)
		}
		return r.array(pointer, depth)
	case json.Number:
		if i, err := strconv.ParseInt(t.String(), 10, 64); err == nil {
			return i, nil
		}
		f, err := t.Float64()
		if err != nil {
			return nil, problem(r.at(), "number is out of range")
		}
		return f, nil
	}
	return tok, nil
}

func (r *jsonReader) object(pointer string, depth int) (any, error) {
	out := map[string]any{}
	for r.dec.More() {
		tok, err := r.dec.Token()
		if err != nil {
			return nil, r.syntax(err)
		}
		key, ok := tok.(string)
		if !ok {
			return nil, problem(r.at(), "malformed JSON: object keys must be strings")
		}
		line := r.at()
		at, err := r.parser.below(pointer, key, line)
		if err != nil {
			return nil, err
		}
		if _, dup := out[key]; dup {
			return nil, duplicateKey(line, pointer, key)
		}
		if err := r.parser.remember(r.lines, at, line); err != nil {
			return nil, err
		}
		tok, err = r.dec.Token()
		if err != nil {
			return nil, r.syntax(err)
		}
		v, err := r.value(tok, at, depth+1)
		if err != nil {
			return nil, err
		}
		out[key] = v
	}
	if _, err := r.dec.Token(); err != nil {
		return nil, r.syntax(err)
	}
	return out, nil
}

func (r *jsonReader) array(pointer string, depth int) (any, error) {
	out := []any{}
	for r.dec.More() {
		tok, err := r.dec.Token()
		if err != nil {
			return nil, r.syntax(err)
		}
		at := pointer + "/" + strconv.Itoa(len(out))
		if err := r.parser.remember(r.lines, at, r.at()); err != nil {
			return nil, err
		}
		v, err := r.value(tok, at, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if _, err := r.dec.Token(); err != nil {
		return nil, r.syntax(err)
	}
	return out, nil
}

func splitAPIVersion(apiVersion string) (group, version string) {
	if i := strings.IndexByte(apiVersion, '/'); i >= 0 {
		return apiVersion[:i], apiVersion[i+1:]
	}
	return "", apiVersion
}

func originFor(path string, d document, item string, line int) contract.ResourceOrigin {
	return contract.ResourceOrigin{Path: path, DocumentIndex: d.index, ItemPath: item, Line: line, Template: d.template}
}
