package room

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Accept fragments and documents with leading comments or a BOM, which the
// standard MIME sniffer does not necessarily recognize as HTML.
func workspaceHTMLMarkup(b []byte) bool {
	z := html.NewTokenizer(bytes.NewReader(b))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken, html.SelfClosingTagToken:
			return true
		}
	}
}

func workspaceHTMLVersion(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// A sandboxed frame can still navigate itself. Remove links, redirects and
// resource hints before the browser sees them. CSP separately confines CSS
// and images and enforces the sandbox even outside the file panel.
func workspaceStaticHTML(text string) ([]byte, error) {
	doc, err := html.ParseWithOptions(strings.NewReader(text), html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, fileError("preview_type_unavailable")
	}
	cleanWorkspaceHTML(doc)
	var out bytes.Buffer
	out.WriteString("<!doctype html>")
	if err := html.Render(&out, doc); err != nil {
		return nil, fileError("preview_type_unavailable")
	}
	return out.Bytes(), nil
}

func cleanWorkspaceHTML(parent *html.Node) {
	for child := parent.FirstChild; child != nil; {
		n := child
		child = n.NextSibling // Save before detaching n.
		if n.Type == html.TextNode {
			continue
		}
		if n.Type != html.ElementNode || n.Namespace != "" {
			parent.RemoveChild(n)
			continue
		}
		switch n.Data {
		case "script", "base", "meta", "link", "iframe", "frame", "frameset", "object", "embed",
			"template", "noscript", "noembed", "noframes", "xmp", "plaintext",
			"input", "textarea", "select", "button", "audio", "video", "source", "track":
			parent.RemoveChild(n)
			continue
		}
		n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool {
			switch a.Key {
			case "class", "id", "style", "title", "lang", "dir", "hidden", "role", "alt",
				"width", "height", "align", "colspan", "rowspan", "scope", "span", "open", "start", "type", "media":
				return false
			case "src":
				const prefix = "data:image/"
				return n.Data != "img" || len(a.Val) < len(prefix) || !strings.EqualFold(a.Val[:len(prefix)], prefix)
			}
			return !strings.HasPrefix(a.Key, "aria-")
		})
		cleanWorkspaceHTML(n)
	}
}

func serveWorkspaceHTML(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(data)
}
