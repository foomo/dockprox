package yamledit

import (
	"bytes"
	"slices"
	"strings"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
)

// Apply returns src with the changes from old to next written into it. old
// is the config src was loaded from (config.LoadRawBytes), next the edited
// one. renames maps an upstream's name in old to its name in next.
//
// When every change is a changed scalar value or a renamed upstream key,
// only those scalars' bytes are replaced. Otherwise src's node tree is
// edited and re-encoded with src's indentation, which drops blank lines.
// A field set to its zero value is removed. If nothing changed, src is
// returned unchanged. A file with anchors or aliases is refused with
// ErrAnchors.
func Apply(src []byte, old, next *config.Config, renames map[string]string) ([]byte, error) {
	oldN, err := encode(old)
	if err != nil {
		return nil, err
	}

	newN, err := encode(next)
	if err != nil {
		return nil, err
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		return nil, errors.Wrap(err, "parse yaml")
	}

	if len(doc.Content) == 0 {
		return render(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{newN}}, 2)
	}

	if hasAnchor(&doc) {
		return nil, ErrAnchors
	}

	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("config is not a YAML mapping")
	}

	e := &editor{original: make(map[string]string, len(renames))}
	for from, to := range renames {
		e.original[to] = from
	}

	e.mapping(root, oldN, newN, "")

	if !e.structural && len(e.splices) == 0 {
		return src, nil
	}

	if !e.structural {
		if out, ok := splice(src, &doc, e.splices); ok {
			return out, nil
		}
	}

	return render(&doc, indent(src))
}

// edit is a changed scalar as it was in the source.
type edit struct {
	line, column int
	style        yaml.Style
	value        string // the scalar's value before the change
	text         string // the new value in the scalar's style
}

type editor struct {
	original   map[string]string // upstream name in next -> name in old
	splices    []edit
	structural bool
}

// mapping edits src, a mapping node of the source, from old to next.
func (e *editor) mapping(src, old, next *yaml.Node, path string) {
	isUpstreams := path == "upstreams"

	origName := func(name string) string {
		if o, ok := e.original[name]; ok && isUpstreams {
			return o
		}

		return name
	}

	keep := map[string]bool{}
	for i := 0; i < len(next.Content); i += 2 {
		keep[origName(next.Content[i].Value)] = true
	}

	for i := 0; i < len(old.Content); i += 2 {
		if name := old.Content[i].Value; !keep[name] {
			if si := keyIndex(src, name); si >= 0 {
				src.Content = slices.Delete(src.Content, si, si+2)
				e.structural = true
			}
		}
	}

	for i := 0; i < len(next.Content); i += 2 {
		name := next.Content[i].Value
		orig := origName(name)

		si := keyIndex(src, orig)
		if si < 0 {
			e.insert(src, next, i, isUpstreams || (path == "" && next.Content[i+1].Kind != yaml.ScalarNode))
			continue
		}

		if orig != name {
			e.set(src.Content[si], name, "!!str")
		}

		var ov *yaml.Node
		if oi := keyIndex(old, orig); oi >= 0 {
			ov = old.Content[oi+1]
		}

		e.merge(&src.Content[si+1], ov, next.Content[i+1], join(path, name))
	}
}

// insert adds the key/value pair at next.Content[i] to src: at the end, or
// after the nearest preceding key in next that src has.
func (e *editor) insert(src, next *yaml.Node, i int, atEnd bool) {
	e.structural = true
	pair := []*yaml.Node{next.Content[i], next.Content[i+1]}

	at := 0
	if atEnd {
		at = len(src.Content)
	} else {
		for j := i - 2; j >= 0; j -= 2 {
			if si := keyIndex(src, next.Content[j].Value); si >= 0 {
				at = si + 2
				break
			}
		}
	}

	src.Content = slices.Insert(src.Content, at, pair...)
}

// merge edits the source node in slot from old to next. old is nil when
// old has no value there.
func (e *editor) merge(slot **yaml.Node, old, next *yaml.Node, path string) {
	if old != nil && same(old, next) {
		return
	}

	src := *slot

	switch {
	case src.Kind == yaml.ScalarNode && next.Kind == yaml.ScalarNode:
		e.set(src, next.Value, next.ShortTag())
	case src.Kind == yaml.MappingNode && next.Kind == yaml.MappingNode:
		if old == nil || old.Kind != yaml.MappingNode {
			old = &yaml.Node{Kind: yaml.MappingNode}
		}

		e.mapping(src, old, next, path)
	case src.Kind == yaml.SequenceNode && next.Kind == yaml.SequenceNode:
		e.sequence(src, old, next, path)
	default:
		next.HeadComment, next.LineComment, next.FootComment = src.HeadComment, src.LineComment, src.FootComment
		*slot = next
		e.structural = true
	}
}

// sequence edits src, a sequence node of the source, from old to next. Items
// of next equal to an item of old reuse that item's node, so its comments
// move with it; a changed item at an unchanged position is edited in place.
func (e *editor) sequence(src, old, next *yaml.Node, path string) {
	if old == nil || old.Kind != yaml.SequenceNode || len(old.Content) != len(src.Content) {
		next.HeadComment, next.LineComment, next.FootComment = src.HeadComment, src.LineComment, src.FootComment
		*src = *next
		e.structural = true

		return
	}

	n := len(next.Content)
	out := make([]*yaml.Node, n)
	used := make([]bool, len(old.Content))

	// Unchanged items at the same position first, then moved ones.
	for j := range n {
		if j < len(old.Content) && same(old.Content[j], next.Content[j]) {
			out[j], used[j] = src.Content[j], true
		}
	}

	for j := range n {
		if out[j] != nil {
			continue
		}

		for i := range old.Content {
			if !used[i] && same(old.Content[i], next.Content[j]) {
				out[j], used[i] = src.Content[i], true
				break
			}
		}
	}

	for j := range n {
		switch {
		case out[j] != nil:
		case j < len(old.Content) && !used[j]:
			used[j] = true
			e.merge(&src.Content[j], old.Content[j], next.Content[j], path)
			out[j] = src.Content[j]
		default:
			out[j] = next.Content[j]
			e.structural = true
		}
	}

	if n != len(src.Content) {
		e.structural = true
	} else {
		for j := range n {
			if out[j] != src.Content[j] {
				e.structural = true
			}
		}
	}

	src.Content = out
}

// set changes the scalar n to value and records the change for splicing.
func (e *editor) set(n *yaml.Node, value, tag string) {
	ed := edit{line: n.Line, column: n.Column, style: n.Style, value: n.Value}

	text := scalarText(n.Style, value, tag)
	if n.Style == 0 && tag == "!!str" && text != value {
		// The value does not read back as a plain string.
		n.Style = yaml.DoubleQuotedStyle
		text = scalarText(n.Style, value, tag)
	}

	ed.text = text
	e.splices = append(e.splices, ed)

	n.Value, n.Tag = value, tag
	if tag != "!!str" {
		// A quoted number or bool would read back as a string.
		n.Style &^= yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle
	}
}

// scalarText renders value in style; it returns "" when the result would
// span lines, which makes splicing fall back to re-encoding.
func scalarText(style yaml.Style, value, tag string) string {
	n := &yaml.Node{Kind: yaml.ScalarNode, Value: value, Tag: tag}
	if tag == "!!str" {
		n.Style = style & (yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle)
	}

	b, err := yaml.Marshal(n)
	if err != nil {
		return ""
	}

	text := strings.TrimSuffix(string(b), "\n")
	if strings.Contains(text, "\n") {
		return ""
	}

	return text
}

// splice replaces each edited scalar's bytes in src. It reports false when
// a scalar cannot be located or the result does not parse to doc.
func splice(src []byte, doc *yaml.Node, edits []edit) ([]byte, bool) {
	lines := bytes.SplitAfter(src, []byte("\n"))

	starts := make([]int, len(lines))
	for i := 1; i < len(lines); i++ {
		starts[i] = starts[i-1] + len(lines[i-1])
	}

	type span struct {
		from, to int
		text     string
	}

	spans := make([]span, 0, len(edits))
	for _, ed := range edits {
		if ed.text == "" || ed.line < 1 || ed.line > len(lines) {
			return nil, false
		}

		line := lines[ed.line-1]

		off, ok := runeOffset(line, ed.column-1)
		if !ok {
			return nil, false
		}

		end, ok := scalarEnd(line[off:], ed)
		if !ok {
			return nil, false
		}

		from := starts[ed.line-1] + off
		spans = append(spans, span{from, from + end, ed.text})
	}

	slices.SortFunc(spans, func(a, b span) int { return b.from - a.from })

	out := slices.Clone(src)

	for i, s := range spans {
		if i > 0 && s.to > spans[i-1].from {
			return nil, false
		}

		out = slices.Concat(out[:s.from], []byte(s.text), out[s.to:])
	}

	var check yaml.Node
	if err := yaml.Unmarshal(out, &check); err != nil || !same(&check, doc) {
		return nil, false
	}

	return out, true
}

// runeOffset returns the byte offset of the n-th rune in line.
func runeOffset(line []byte, n int) (int, bool) {
	for i := range string(line) {
		if n == 0 {
			return i, true
		}

		n--
	}

	return 0, false
}

// scalarEnd returns the length of the scalar ed at the start of s, which
// holds the rest of its line.
func scalarEnd(s []byte, ed edit) (int, bool) {
	switch ed.style { //nolint:exhaustive // other styles are not spliced
	case 0:
		return len(ed.value), bytes.HasPrefix(s, []byte(ed.value))
	case yaml.DoubleQuotedStyle:
		if len(s) == 0 || s[0] != '"' {
			return 0, false
		}

		for i := 1; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '"':
				return i + 1, true
			case '\n':
				return 0, false
			}
		}
	case yaml.SingleQuotedStyle:
		if len(s) == 0 || s[0] != '\'' {
			return 0, false
		}

		for i := 1; i < len(s); i++ {
			switch {
			case s[i] == '\'' && i+1 < len(s) && s[i+1] == '\'':
				i++
			case s[i] == '\'':
				return i + 1, true
			case s[i] == '\n':
				return 0, false
			}
		}
	}

	return 0, false
}

// encode returns c as a mapping node without zero-valued fields.
func encode(c *config.Config) (*yaml.Node, error) {
	if c == nil {
		c = &config.Config{}
	}

	var n yaml.Node
	if err := n.Encode(c); err != nil {
		return nil, errors.Wrap(err, "encode config")
	}

	prune(&n)

	return &n, nil
}

// prune removes mapping entries with zero values, recursively.
func prune(n *yaml.Node) {
	for _, c := range n.Content {
		prune(c)
	}

	if n.Kind != yaml.MappingNode {
		return
	}

	kept := n.Content[:0]
	for i := 0; i < len(n.Content); i += 2 {
		if !isZero(n.Content[i+1]) {
			kept = append(kept, n.Content[i], n.Content[i+1])
		}
	}

	n.Content = kept
}

func isZero(n *yaml.Node) bool {
	if n.Kind != yaml.ScalarNode {
		return len(n.Content) == 0
	}

	switch n.ShortTag() {
	case "!!null":
		return true
	case "!!str":
		return n.Value == ""
	case "!!int":
		return n.Value == "0"
	case "!!bool":
		return n.Value == "false"
	}

	return false
}

// same reports whether a and b hold the same data, ignoring style,
// comments and position.
func same(a, b *yaml.Node) bool {
	if a.Kind != b.Kind || a.Value != b.Value || len(a.Content) != len(b.Content) {
		return false
	}

	if a.Kind == yaml.ScalarNode && a.ShortTag() != b.ShortTag() {
		return false
	}

	for i := range a.Content {
		if !same(a.Content[i], b.Content[i]) {
			return false
		}
	}

	return true
}

func hasAnchor(n *yaml.Node) bool {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return true
	}

	return slices.ContainsFunc(n.Content, hasAnchor)
}

func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}

	return -1
}

func join(path, key string) string {
	if path == "" {
		return key
	}

	return path + "." + key
}

// indent returns the indentation src uses: the step from the first block
// mapping key to its first more-indented line. It defaults to 2.
func indent(src []byte) int {
	parent := -1

	for line := range strings.SplitSeq(string(src), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		depth := len(line) - len(trimmed)
		if parent >= 0 && depth > parent {
			return min(max(depth-parent, 2), 9)
		}

		parent = -1
		if strings.HasSuffix(strings.TrimRight(trimmed, " "), ":") {
			parent = depth
		}
	}

	return 2
}

func render(doc *yaml.Node, indent int) ([]byte, error) {
	var buf bytes.Buffer

	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(indent)

	if err := enc.Encode(doc); err != nil {
		return nil, errors.Wrap(err, "encode yaml")
	}

	if err := enc.Close(); err != nil {
		return nil, errors.Wrap(err, "encode yaml")
	}

	return buf.Bytes(), nil
}
