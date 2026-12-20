package localtasks

import (
	"bytes"
	"fmt"
	"image/png"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestExample(t *testing.T) {
	root := os.DirFS("../../../docs/examples/export")
	var files []File
	err := fs.WalkDir(root, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(root, name)
		files = append(files, File{name, d.Type(), data})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(files)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tasks) != 3 || !strings.Contains(p.Body, "```mermaid") || p.Acceptance == "" {
		t.Fatal(p.Document)
	}
	v := p.Tasks[2]
	if v.ID != "verify" || !slices.Equal(v.DependsOn, []string{"api", "ui"}) || v.DesignDoc != "![导出流程](../assets/export-flow.png)" || !strings.HasPrefix(v.Acceptance, "- 空结果") {
		t.Fatal(v)
	}
	if _, err := png.Decode(bytes.NewReader(p.Files["assets/export-flow.png"])); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		data := bytes.Clone(f.Data)
		clear(f.Data)
		if !bytes.Equal(p.Files[f.Name], data) {
			t.Fatal(f.Name)
		}
	}
}

func draft(ids ...string) Plan {
	p := Plan{Document: Document{Title: "Plan"}}
	for _, id := range ids {
		p.Tasks = append(p.Tasks, PlanTask{Key: id, Document: Document{Title: "task", Body: "work"}})
	}
	return p
}

func TestPlanSections(t *testing.T) {
	plan := draft("001")
	plan.Title = "true: \"demo\""
	plan.DesignDoc = "设计"
	item := &plan.Tasks[0]
	item.Body = "> ## 设计说明\r\n\r\n```\r\n## 验收标准\r\n```\r\n\r\n设计说明\r\n---\r\n\r\n图\r\n\r\n## 备注\r\n正文"
	item.Acceptance = "通过\n\n### 细节\n检查"
	p, err := plan.Package()
	if err != nil {
		t.Fatal(err)
	}
	v := p.Tasks[0]
	if p.Document != plan.Document || v.ID != "001" || v.DesignDoc != "图" || v.Acceptance != item.Acceptance || v.Body != "> ## 设计说明\r\n\r\n```\r\n## 验收标准\r\n```\r\n\r\n## 备注\r\n正文" {
		t.Fatal(p.Document, v)
	}
	item.DesignDoc = "duplicate"
	if _, err := plan.Package(); err == nil || !strings.Contains(err.Error(), "设计说明") {
		t.Fatal(err)
	}
	item.Body = "work\n```"
	if _, err := plan.Package(); err == nil {
		t.Fatal("lost generated sections")
	}
}

func raw(header, body string) []File {
	return []File{{Name: "README.md", Data: []byte("---\ntitle: Set\n---\n")}, {Name: "tasks/a.md", Data: []byte("---\n" + header + "\n---\n" + body)}}
}

func TestRestrictedHeader(t *testing.T) {
	for _, header := range []string{
		"title: A",
		"id: a",
		"title: ' '\nid: a",
		"id: 001\ntitle: A",
		"id: a\ntitle: false",
		"id: a\ntitle: A\nid: b",
		"id: a\ntitle: A\nstate: open",
		"id: a\ntitle: A\ndepends_on: b",
		"id: a\ntitle: A\ndepends_on: [2]",
		"id: ! a\ntitle: A",
		"id: !!str a\ntitle: A",
		"id: !custom a\ntitle: A",
		"id: &a val\ntitle: *a",
		"id: a\ntitle: A\n...\n--- {id: b}",
		"id: a\ntitle: A\xff",
	} {
		if _, err := Parse(raw(header, "work")); err == nil || !strings.Contains(err.Error(), "tasks/a.md") {
			t.Errorf("%q: %v", header, err)
		}
	}
}

func TestAssetPaths(t *testing.T) {
	const header = "id: a\ntitle: A"
	asset := File{Name: "assets/a b.png", Data: []byte("image")}
	files := append(raw(header, "![x][ref]\n\n[ref]: ../assets/a%20b.png"), asset)
	files[0].Data = append(files[0].Data, "![x](assets/a%20b.png)"...)
	if _, err := Parse(files); err != nil {
		t.Fatal(err)
	}
	for _, dst := range []string{
		"../assets/missing",
		"../../assets/a%20b.png",
		"../assets/%2e%2e/README.md",
		"/assets/a",
		"https://example.com/a",
		"file:///a",
		"../tasks/a.md",
	} {
		if _, err := Parse(append(raw(header, "![x]("+dst+")"), asset)); err == nil || !strings.Contains(err.Error(), "image") {
			t.Errorf("%s: %v", dst, err)
		}
	}
	for _, bad := range []File{
		asset,
		{Name: "assets/A b.png"},
		{Name: "assets/a b.png/x"},
		{Name: "assets/../x"},
		{Name: "assets/ln", Mode: fs.ModeSymlink},
		{Name: "other.md"},
		{Name: "assets/large", Data: make([]byte, MaxFileBytes+1)},
	} {
		if _, err := Parse(append(files, bad)); err == nil {
			t.Error(bad.Name)
		}
	}
}

func TestGraph(t *testing.T) {
	plan := draft("d", "c", "b", "a", "e")
	plan.Tasks[0].DependsOn = []string{"b", "c"}
	plan.Tasks[1].DependsOn = []string{"a"}
	plan.Tasks[2].DependsOn = []string{"a"}
	p, err := plan.Package()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]State{}
	busy := map[string]bool{}
	check := func(want ...string) Progress {
		t.Helper()
		got, err := p.Evaluate(states, busy)
		if err != nil || !slices.Equal(got.Ready, want) {
			t.Fatal(got, err)
		}
		return got
	}
	check("a", "e")
	states["e"] = Cancelled
	states["a"] = Completed
	check("b", "c")
	busy["b"] = true
	check("c")
	delete(busy, "b")
	states["c"] = Completed
	check("b")
	states["b"] = Cancelled
	if v := check(); v.AllCompleted || !slices.Equal(v.BlockedBy["d"], []string{"b"}) {
		t.Fatal(v)
	}
	states["b"] = Completed
	check("d")
	states["d"] = Completed
	if v := check(); !v.AllCompleted || v.AllCancelled {
		t.Fatal(v)
	}
	for id := range states {
		states[id] = Cancelled
	}
	if v := check(); v.AllCompleted || !v.AllCancelled {
		t.Fatal(v)
	}
}

func TestInvalidGraph(t *testing.T) {
	for _, tc := range []struct {
		deps []string
		want string
	}{
		{[]string{"b"}, "b → b"}, {[]string{"a"}, "a → b → a"}, {[]string{"c", "c"}, "duplicate"}, {[]string{"missing"}, "missing"}, {[]string{"set/c"}, "local"},
	} {
		p := draft("a", "b", "c")
		p.Tasks[0].DependsOn = []string{"b"}
		p.Tasks[1].DependsOn = tc.deps
		if _, err := p.Package(); err == nil || !strings.Contains(err.Error(), "tasks/002.md: depends_on") || !strings.Contains(err.Error(), tc.want) {
			t.Error(tc, err)
		}
	}
	empty := draft("a")
	empty.Tasks[0].Body = "## 验收标准\nonly"
	for _, p := range []Plan{draft(), draft("a", "a"), empty} {
		if _, err := p.Package(); err == nil {
			t.Error(p)
		}
	}
}

func TestLimits(t *testing.T) {
	ids := make([]string, MaxTasks+1)
	for i := range ids {
		ids[i] = fmt.Sprint(i)
	}
	p := draft(ids[:MaxTasks]...)
	p.Tasks[0].DependsOn = ids[1 : MaxDependencies+1]
	if _, err := p.Package(); err != nil {
		t.Fatal(err)
	}
	p.Tasks[0].DependsOn = ids[1 : MaxDependencies+2]
	if _, err := p.Package(); err == nil {
		t.Fatal("accepted too many dependencies")
	}
	if _, err := draft(ids...).Package(); err == nil {
		t.Fatal("accepted too many tasks")
	}
}
