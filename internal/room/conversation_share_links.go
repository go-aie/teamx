package room

import (
	"bytes"
	"context"
	"html"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	maxShareLinks      = 512
	maxShareCandidates = 128
	maxShareScanBytes  = 8 << 20
)

var shareMarkdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough))

// Match linkAttribute in markdown.mjs. Expanding all HTML entities or decoding
// twice could select a different file from the one the author can open.
var shareLinkEntity = regexp.MustCompile(`(?i)&(amp|quot|apos|lt|gt|#[0-9]{1,7}|#x[0-9a-f]{1,6});`)

func decodeShareLinkEntity(entity string) string {
	if entity[1] != '#' {
		return html.UnescapeString(strings.ToLower(entity))
	}
	digits, base := entity[2:len(entity)-1], 10
	if digits[0] == 'x' || digits[0] == 'X' {
		digits, base = digits[1:], 16
	}
	value, _ := strconv.ParseInt(digits, base, 32)
	if value == 0 {
		return "\uFFFD"
	}
	return string(rune(value))
}

// Message links are rooted at the author's workspace. Match workspaceFilePath:
// decode once, permit internal "..", and never clean an escaping path into it.
func shareWorkspacePath(raw []byte) string {
	href := string(util.UnescapePunctuations(raw))
	if strings.Contains(href, "&") {
		href = shareLinkEntity.ReplaceAllStringFunc(href, decodeShareLinkEntity)
	}
	if strings.ContainsAny(href, "?#") {
		return ""
	}
	p, err := url.PathUnescape(href)
	if err != nil || !workspaceFilePathCharacters(p) {
		return ""
	}
	p = path.Clean(p)
	if p == "." || !validWorkspaceFilePath(p) {
		return ""
	}
	return p
}

type shareFileRef struct {
	Seq    uint64 `json:"seq"`
	Number int    `json:"number"`
	Link   int    `json:"link"`
}

type shareFileLink struct {
	Marker    string         `json:"marker"`
	File      *shareFileView `json:"file,omitempty"`
	Candidate string         `json:"candidate,omitempty"`
}

type shareLinkTarget struct {
	raw    []byte
	path   string
	marker string
	links  []int
}

// Goldmark keeps link destinations as slices of the original Markdown, even
// for reference links. Replace only those spans, never matching text in code,
// labels or other URLs. A reference definition can serve multiple occurrences.
func shareLinks(body string, visit func(string, int, string)) (string, int) {
	if !strings.Contains(body, "[") {
		return body, 0
	}
	src := []byte(body)
	doc := shareMarkdown.Parser().Parse(text.NewReader(src))
	targets := map[*byte]*shareLinkTarget{}
	count := 0
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var dest []byte
		eligible := false
		switch n := node.(type) {
		case *ast.Link:
			dest = n.Destination
			eligible = n.FirstChild() != nil
			for parent := n.Parent(); parent != nil; parent = parent.Parent() {
				switch parent.(type) {
				case *ast.Blockquote, *ast.Image:
					eligible = false
				}
			}
		case *ast.Image:
			dest = n.Destination
		case *ast.LinkReferenceDefinition:
			dest = n.Destination
		default:
			return ast.WalkContinue, nil
		}
		if len(dest) == 0 {
			return ast.WalkContinue, nil
		}
		target := targets[&dest[0]]
		if target == nil {
			p := shareWorkspacePath(dest)
			if p == "" {
				return ast.WalkContinue, nil
			}
			target = &shareLinkTarget{raw: dest, path: p}
			targets[&dest[0]] = target
		}
		if eligible {
			count++
			target.links = append(target.links, count)
		}
		return ast.WalkContinue, nil
	})
	if len(targets) == 0 {
		return body, 0
	}
	// A hand-written marker (including escaped punctuation) cannot reuse a
	// generated link. Keep replacement size bounded even for long messages.
	prefix := "#teamx-file-"
	plain := strings.ReplaceAll(body, "\\", "")
	for i := 1; strings.Contains(plain, prefix); i++ {
		prefix = "#teamx-file" + strconv.Itoa(i) + "-"
	}
	var out strings.Builder
	last, index := 0, 0
	for i := range src {
		target := targets[&src[i]]
		if target == nil || i < last || !bytes.HasPrefix(src[i:], target.raw) {
			continue
		}
		index++
		target.marker = prefix + strconv.Itoa(index)
		out.Write(src[last:i])
		out.WriteString(target.marker)
		last = i + len(target.raw)
		for _, link := range target.links {
			visit(target.path, link, target.marker)
		}
	}
	out.Write(src[last:])
	return out.String(), count
}

func shareFileSourceID(room RoomIdentity, m RoomMessage, p string) string {
	id, _ := shareDigest([]string{room.RoomID, room.RoomInstance, m.Author.ID, m.AuthorMembershipID, m.WorkspaceRootID, p})
	return id
}

func shareCandidateID(boundary, source string) string {
	return shareTokenDigest(boundary + source)
}

func (p shareMessagePreview) projectLinks(m RoomMessage, out *shareMessage) {
	seen := map[string]bool{}
	out.Text, _ = shareLinks(out.Text, func(name string, link int, marker string) {
		if m.Author.Kind != "agent" || seen[marker] {
			return
		}
		seen[marker] = true
		item := shareFileLink{Marker: marker}
		source := shareFileSourceID(p.room, m, name)
		if p.fileBoundary != "" {
			item.Candidate = shareCandidateID(p.fileBoundary, source)
		}
		for i := range p.files {
			file := &p.files[i]
			if file.Source != source {
				continue
			}
			for _, ref := range file.Refs {
				if ref == (shareFileRef{m.Seq, out.Number, link}) {
					item.File = &file.shareFileView
					break
				}
			}
		}
		out.Links = append(out.Links, item)
	})
}

// Scan all visible messages before paging. Hitting a budget disables file
// selection for this preview without interfering with text-only sharing.
func (h shareMessageHistory) fileCandidates(ctx context.Context, p shareMessagePreview, boundary string) ([]shareFileCandidate, error) {
	deadline := time.Now().Add(2 * time.Second)
	var files []shareFileCandidate
	bySource := map[string]int{}
	size, count, number := 0, 0, 0
	for _, m := range h.room.Messages[:p.throughSeq-p.clearedThrough] {
		if !p.includes(m.Seq) || !h.room.shareableMessage(m, p.owner) {
			continue
		}
		number++
		if m.Author.Kind != "agent" || !strings.Contains(m.Text, "[") {
			continue
		}
		size += len(m.Text)
		if size > maxShareScanBytes || ctx.Err() != nil || time.Now().After(deadline) {
			return nil, errShareScanLimit
		}
		msg, err := p.message(m, number, nil)
		if err != nil {
			return nil, err
		}
		// Rendering mentions can change Markdown syntax. Never let a display
		// name introduce a new file or redirect an existing link.
		var original map[int]string
		if msg.Text != m.Text {
			original = map[int]string{}
			shareLinks(m.Text, func(name string, link int, _ string) { original[link] = name })
		}
		_, n := shareLinks(msg.Text, func(name string, link int, _ string) {
			if original != nil && original[link] != name {
				return
			}
			if count+link > maxShareLinks {
				return
			}
			source := shareFileSourceID(p.room, m, name)
			i, ok := bySource[source]
			if !ok {
				i = len(files)
				bySource[source] = i
				files = append(files, shareFileCandidate{shareFileInfo: shareFileInfo{Candidate: shareCandidateID(boundary, source), Source: source, Path: name, Author: msg.Name, shareFileView: shareFileView{Name: path.Base(name)}}})
			}
			f := &files[i]
			f.Refs = append(f.Refs, shareFileRef{m.Seq, number, link})
			if len(f.Messages) == 0 || f.Messages[len(f.Messages)-1] != number {
				f.Messages = append(f.Messages, number)
			}
		})
		count += n
		if count > maxShareLinks || len(files) > maxShareCandidates || time.Now().After(deadline) {
			return nil, errShareScanLimit
		}
	}
	return files, nil
}
