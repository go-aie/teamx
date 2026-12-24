// Package localtasks manages Markdown task sets and manual results within a
// Space. The source conversation supplies the authenticated owner.
package localtasks

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	MaxFiles        = 512
	MaxFileBytes    = 8 << 20
	MaxPackageBytes = 32 << 20
	MaxTasks        = 255
	MaxDependencies = 32
)

// File is an explicit, unpacked entry. Importers must enforce the same limits
// while streaming, before allocating the entire input, and never follow links.
type File struct {
	Name string
	Mode fs.FileMode
	Data []byte
}

type Document struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	DesignDoc  string `json:"design_doc,omitempty"`
	Acceptance string `json:"acceptance,omitempty"`
}

type Task struct {
	Document
	ID        string   `json:"id"`
	DependsOn []string `json:"depends_on,omitempty"`
	File      string   `json:"file"`
}

type Package struct {
	Document
	Tasks []Task            // sorted by ID
	Files map[string][]byte // original bytes, including attachments
}

// TaskFile returns the path for a task ID, or an empty string if absent.
func (p *Package) TaskFile(id string) string {
	i, ok := slices.BinarySearchFunc(p.Tasks, id, func(t Task, key string) int {
		return strings.Compare(t.ID, key)
	})
	if !ok {
		return ""
	}
	return p.Tasks[i].File
}

func Parse(files []File) (*Package, error) {
	if len(files) > MaxFiles {
		return nil, fmt.Errorf("package exceeds %d files", MaxFiles)
	}
	p := &Package{Files: make(map[string][]byte)}
	paths := map[string]string{}
	fold := cases.Fold()
	total := 0
	for _, f := range files {
		name := f.Name
		if !f.Mode.IsRegular() || !validPath(name) {
			return nil, fmt.Errorf("%q: expected regular README.md, tasks/*.md or assets/*", name)
		}
		// Detect file/directory conflicts as well as collisions on case-insensitive volumes.
		for dir := name; dir != "."; dir = path.Dir(dir) {
			key := fold.String(norm.NFC.String(dir))
			if old, ok := paths[key]; ok && (old != dir || dir == name || p.Files[dir] != nil) {
				return nil, fmt.Errorf("%s: path conflicts with %s", name, old)
			}
			paths[key] = dir
		}
		if len(f.Data) > MaxFileBytes || len(f.Data) > MaxPackageBytes-total {
			return nil, fmt.Errorf("%s: file or package byte limit exceeded", name)
		}
		total += len(f.Data)
		p.Files[name] = append([]byte{}, f.Data...)
	}
	if _, ok := p.Files["README.md"]; !ok {
		return nil, fmt.Errorf("README.md: missing")
	}
	for _, f := range files {
		if strings.HasPrefix(f.Name, "assets/") {
			continue
		}
		task, err := parseMarkdown(f.Name, p.Files)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		if f.Name == "README.md" {
			p.Document = task.Document
			continue
		}
		if len(p.Tasks) >= MaxTasks {
			return nil, fmt.Errorf("%s: exceeds %d tasks", f.Name, MaxTasks)
		}
		p.Tasks = append(p.Tasks, task)
	}
	slices.SortFunc(p.Tasks, func(a, b Task) int { return strings.Compare(a.ID, b.ID) })
	if err := p.validateGraph(); err != nil {
		return nil, err
	}
	return p, nil
}

func validPath(name string) bool {
	if len(name) > 4096 || !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00\r\n") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
	}
	return name == "README.md" || strings.HasPrefix(name, "assets/") ||
		path.Dir(name) == "tasks" && strings.HasSuffix(name, ".md")
}

// Plan is the inline task_plan payload. Keys are data, never filenames.
type Plan struct {
	Document
	Tasks []PlanTask `json:"tasks"`
}
type PlanTask struct {
	Document
	Key       string   `json:"key"`
	DependsOn []string `json:"depends_on,omitempty"`
}

func (plan Plan) Package() (*Package, error) {
	if len(plan.Tasks) > MaxTasks {
		return nil, fmt.Errorf("tasks: exceeds %d tasks", MaxTasks)
	}
	files := make([]File, 0, len(plan.Tasks)+1)
	total := 0
	expected := make(map[string]Document)
	add := func(name string, item PlanTask) error {
		f, err := item.markdown(name)
		if err != nil {
			return err
		}
		total += len(f.Data)
		if len(f.Data) > MaxFileBytes || total > MaxPackageBytes {
			return fmt.Errorf("%s: file or package byte limit exceeded", name)
		}
		files = append(files, f)
		expected[name] = item.Document
		return nil
	}
	if err := add("README.md", PlanTask{Document: plan.Document}); err != nil {
		return nil, err
	}
	for i, item := range plan.Tasks {
		if err := add(fmt.Sprintf("tasks/%03d.md", i+1), item); err != nil {
			return nil, err
		}
	}
	p, err := Parse(files)
	if err != nil {
		return nil, err
	}
	// An unclosed fence or another heading can swallow generated sections.
	if !plan.Document.sectionsMatch(p.Document) {
		return nil, fmt.Errorf("README.md: check Markdown boundaries around design_doc and acceptance")
	}
	for _, t := range p.Tasks {
		if !expected[t.File].sectionsMatch(t.Document) {
			return nil, fmt.Errorf("%s: check Markdown boundaries around design_doc and acceptance", t.File)
		}
	}
	return p, nil
}

func (want Document) sectionsMatch(got Document) bool {
	return (want.DesignDoc == "" || strings.TrimSpace(want.DesignDoc) == got.DesignDoc) &&
		(want.Acceptance == "" || strings.TrimSpace(want.Acceptance) == got.Acceptance)
}

func (item PlanTask) markdown(name string) (File, error) {
	if len(item.DependsOn) > MaxDependencies {
		return File{}, fmt.Errorf("%s: depends_on exceeds %d", name, MaxDependencies)
	}
	size := 0
	for _, v := range append([]string{item.Title, item.Key, item.Body, item.DesignDoc, item.Acceptance}, item.DependsOn...) {
		size += len(v)
		if size > MaxFileBytes || !utf8.ValidString(v) {
			return File{}, fmt.Errorf("%s: invalid UTF-8 or file too large", name)
		}
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	if name != "README.md" {
		fmt.Fprintf(&b, "id: %q\n", item.Key)
		if len(item.DependsOn) > 0 {
			b.WriteString("depends_on:\n")
			for _, id := range item.DependsOn {
				fmt.Fprintf(&b, "  - %q\n", id)
			}
		}
	}
	fmt.Fprintf(&b, "title: %q\n---\n\n%s\n", item.Title, item.Body)
	if item.DesignDoc != "" {
		fmt.Fprintf(&b, "\n## 设计说明\n\n%s\n", item.DesignDoc)
	}
	if item.Acceptance != "" {
		fmt.Fprintf(&b, "\n%s\n\n%s\n", AcceptanceHeading, item.Acceptance)
	}
	return File{Name: name, Data: b.Bytes()}, nil
}
