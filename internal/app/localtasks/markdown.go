package localtasks

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.yaml.in/yaml/v3"
)

const (
	acceptanceTitle   = "验收标准"
	AcceptanceHeading = "## " + acceptanceTitle
)

func parseMarkdown(name string, files map[string][]byte) (Task, error) {
	t := Task{File: name}
	raw := files[name]
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return t, fmt.Errorf("expected UTF-8 Markdown without NUL")
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	line, rest, ok := bytes.Cut(raw, []byte("\n"))
	if !ok || string(bytes.TrimSuffix(line, []byte("\r"))) != "---" {
		return t, fmt.Errorf("expected --- front matter")
	}
	source := rest
	for {
		line, next, more := bytes.Cut(source, []byte("\n"))
		if string(bytes.TrimSuffix(line, []byte("\r"))) == "---" {
			if err := t.readHeader(rest[:len(rest)-len(source)]); err != nil {
				return t, err
			}
			source = next
			break
		}
		if !more {
			return t, fmt.Errorf("missing closing ---")
		}
		source = next
	}
	doc := goldmark.DefaultParser().Parse(text.NewReader(source))
	if err := t.sections(doc, source); err != nil {
		return t, err
	}
	if name != "README.md" && t.Body == "" {
		return t, fmt.Errorf("body is required")
	}
	err := ast.Walk(doc, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && enter {
			if err := checkImage(name, img.Destination, files); err != nil {
				return ast.WalkStop, err
			}
		}
		return ast.WalkContinue, nil
	})
	return t, err
}

// Decode nodes, not structs: YAML's automatic scalar conversions would turn
// unquoted numeric IDs into strings and hide input mistakes.
func (t *Task) readHeader(data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return fmt.Errorf("front matter: %w", err)
	}
	if err := dec.Decode(new(yaml.Node)); err != io.EOF {
		return fmt.Errorf("front matter: expected one YAML document")
	}
	// yaml.v3 drops the non-specific ! tag from Node.Style.
	plain := func(n *yaml.Node, kind yaml.Kind, tag string) bool {
		if n.Kind != kind || n.ShortTag() != tag || n.Anchor != "" || n.Style&yaml.TaggedStyle != 0 {
			return false
		}
		if !bytes.Contains(data, []byte("!")) {
			return true
		}
		line := data
		for i := 1; i < n.Line; i++ {
			_, line, _ = bytes.Cut(line, []byte("\n"))
		}
		for i := 1; i < n.Column && len(line) > 0; i++ {
			_, size := utf8.DecodeRune(line)
			line = line[size:]
		}
		return len(line) == 0 || line[0] != '!'
	}
	root := doc.Content[0]
	if !plain(root, yaml.MappingNode, "!!map") {
		return fmt.Errorf("front matter: expected untagged mapping")
	}
	seen := map[string]bool{}
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if !plain(k, yaml.ScalarNode, "!!str") {
			return fmt.Errorf("line %d: expected string key", k.Line+1)
		}
		if seen[k.Value] {
			return fmt.Errorf("duplicate field %q", k.Value)
		}
		seen[k.Value] = true
		if k.Value != "title" && (t.File == "README.md" || k.Value != "id" && k.Value != "depends_on") {
			return fmt.Errorf("unknown field %q", k.Value)
		}
		if k.Value == "depends_on" {
			if !plain(v, yaml.SequenceNode, "!!seq") {
				return fmt.Errorf("depends_on: expected string list")
			}
			if len(v.Content) > MaxDependencies {
				return fmt.Errorf("depends_on exceeds %d", MaxDependencies)
			}
			for j, id := range v.Content {
				if !plain(id, yaml.ScalarNode, "!!str") || !validID(id.Value) {
					return fmt.Errorf("depends_on[%d]: expected local string ID", j)
				}
				t.DependsOn = append(t.DependsOn, id.Value)
			}
			continue
		}
		if !plain(v, yaml.ScalarNode, "!!str") {
			return fmt.Errorf("%s: expected untagged string", k.Value)
		}
		if k.Value == "title" {
			t.Title = v.Value
		} else {
			t.ID = v.Value
		}
	}
	if strings.TrimSpace(t.Title) == "" || strings.ContainsRune(t.Title, 0) {
		return fmt.Errorf("title is required")
	}
	if t.File != "README.md" && !validID(t.ID) {
		return fmt.Errorf("id: expected local string ID")
	}
	return nil
}

func validID(id string) bool {
	return id != "" && strings.TrimSpace(id) == id && !strings.ContainsAny(id, "/\\:\r\n\x00")
}

func lineEnd(src []byte, start int) int {
	if i := bytes.IndexByte(src[start:], '\n'); i >= 0 {
		return start + i + 1
	}
	return len(src)
}

// Slice the original source between top-level headings. Rendering the AST
// would lose fences, comments, link definitions and formatting.
func (t *Task) sections(doc ast.Node, src []byte) error {
	dest := &t.Body
	seen := map[string]bool{}
	start := 0
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		h, ok := n.(*ast.Heading)
		if !ok || h.Level > 2 {
			continue
		}
		pos := h.Pos()
		if h.Lines().Len() > 0 {
			pos = h.Lines().At(0).Start
		}
		if pos < 0 {
			continue
		}
		begin := bytes.LastIndexByte(src[:pos], '\n') + 1
		end := lineEnd(src, pos)
		title := ""
		if h.Level == 2 {
			title = strings.TrimSpace(string(h.Lines().Value(src)))
		}
		if title != "设计说明" && title != acceptanceTitle {
			if dest != &t.Body {
				*dest = strings.TrimSpace(string(src[start:begin]))
				dest = &t.Body
				start = begin
			}
			continue
		}
		if seen[title] {
			return fmt.Errorf("duplicate section %s", title)
		}
		seen[title] = true
		*dest += string(src[start:begin])
		if !bytes.HasPrefix(bytes.TrimSpace(src[begin:end]), []byte("#")) {
			end = lineEnd(src, end)
		}
		start = end
		if title == "设计说明" {
			dest = &t.DesignDoc
		} else {
			dest = &t.Acceptance
		}
	}
	*dest += string(src[start:])
	t.Body = strings.TrimSpace(t.Body)
	t.DesignDoc = strings.TrimSpace(t.DesignDoc)
	t.Acceptance = strings.TrimSpace(t.Acceptance)
	return nil
}

// Flag a misplaced plan criterion only on new edits. Reinterpreting old
// headings during Parse would change already frozen execution inputs.
func (p *Package) hasPlanAcceptanceHeading() bool {
	const title = "计划级验收标准"
	if !strings.Contains(p.Body, title) {
		return false
	}
	src := []byte(p.Body)
	doc := goldmark.DefaultParser().Parse(text.NewReader(src))
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok && h.Level == 2 && strings.TrimSpace(string(h.Lines().Value(src))) == title {
			return true
		}
	}
	return false
}

func checkImage(name string, dst []byte, files map[string][]byte) error {
	u, err := url.Parse(string(util.URLEscape(dst, true)))
	if err != nil || bytes.HasPrefix(dst, []byte("/")) || u.Scheme != "" || u.Host != "" || u.Path == "" || path.IsAbs(u.Path) || strings.ContainsAny(u.Path, "\\:") {
		return fmt.Errorf("image %q: expected relative asset path", dst)
	}
	target := path.Join(path.Dir(name), u.Path)
	if !strings.HasPrefix(target, "assets/") {
		return fmt.Errorf("image %q: outside assets/", dst)
	}
	if _, ok := files[target]; !ok {
		return fmt.Errorf("image %q: missing %s", dst, target)
	}
	return nil
}
