package gmail

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// HTML is external material, never a presentation payload. Keep useful reading
// structure and link destinations in plain text, without fetching any resource.
func htmlText(source string) (string, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	var out mailText
	out.node(doc)
	return out.String(), nil
}

type mailText struct {
	strings.Builder
	space  bool
	breaks int
}

func (w *mailText) boundary(lines int) {
	w.space = false
	w.breaks = max(w.breaks, lines)
}

func (w *mailText) raw(s string) {
	if s == "" {
		return
	}
	if w.Len() > 0 {
		if w.breaks > 0 {
			w.WriteString(strings.Repeat("\n", w.breaks))
		} else if w.space {
			w.WriteByte(' ')
		}
	}
	w.breaks, w.space = 0, false
	w.WriteString(s)
}

func (w *mailText) text(s string) {
	for _, r := range s {
		if unicode.IsSpace(r) {
			w.space = true
		} else {
			w.raw(string(r))
		}
	}
}

func htmlAttr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func (w *mailText) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c)
	}
}

func (w *mailText) node(n *html.Node) {
	if n.Type == html.TextNode {
		w.text(n.Data)
		return
	}
	if n.Type != html.ElementNode {
		w.children(n)
		return
	}
	switch n.Data {
	case "head", "script", "style", "iframe", "object", "embed", "svg", "math", "template", "noscript":
		return
	case "br":
		w.boundary(1)
		return
	case "hr":
		w.boundary(2)
		return
	case "img":
		// Useful alt text survives; trackers without alt text contribute nothing.
		if alt := htmlAttr(n, "alt"); alt != "" {
			w.space = true
			w.text(alt)
			w.space = true
		}
		return
	case "a":
		var label mailText
		label.children(n)
		text := label.String()
		href := mailLink(htmlAttr(n, "href"))
		if text == "" {
			text = href
		} else if href != "" && href != text {
			text += " (" + href + ")"
		}
		w.raw(text)
		return
	case "ul", "ol":
		w.boundary(1)
		index := 1
		if start, err := strconv.Atoi(htmlAttr(n, "start")); err == nil {
			index = start
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode || c.Data != "li" {
				w.node(c)
				continue
			}
			var item mailText
			item.children(c)
			if text := item.String(); text != "" {
				prefix := "- "
				if n.Data == "ol" {
					prefix = strconv.Itoa(index) + ". "
				}
				w.raw(prefix + strings.ReplaceAll(text, "\n", "\n  "))
				w.boundary(1)
			}
			index++
		}
		w.boundary(1)
		return
	case "tr":
		w.boundary(1)
		// Presentation tables are email layout, not tabular business data.
		var cells []*html.Node
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
				cells = append(cells, c)
			}
		}
		layout := len(cells) < 2
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Data == "table" {
				layout = layout || strings.EqualFold(htmlAttr(p, "role"), "presentation")
				break
			}
		}
		if layout {
			w.children(n)
		} else {
			var values []string
			for _, c := range cells {
				var cell mailText
				cell.children(c)
				values = append(values, strings.NewReplacer("\n\n", "; ", "\n", "; ").Replace(cell.String()))
			}
			w.raw(strings.Join(values, " | "))
		}
		w.boundary(1)
		return
	case "pre":
		w.boundary(2)
		// Preserve preformatted text without interpreting its contents as markup.
		var text strings.Builder
		var collect func(*html.Node)
		collect = func(c *html.Node) {
			if c.Type == html.ElementNode {
				switch c.Data {
				case "script", "style", "iframe", "object", "svg", "math", "template":
					return
				}
			}
			if c.Type == html.TextNode {
				text.WriteString(c.Data)
			}
			for child := c.FirstChild; child != nil; child = child.NextSibling {
				collect(child)
			}
		}
		collect(n)
		w.raw(strings.TrimRight(text.String(), "\r\n"))
		w.boundary(2)
		return
	}
	lines := 0
	switch n.Data {
	case "p", "h1", "h2", "h3", "h4", "h5", "h6", "blockquote", "table":
		lines = 2
	case "div", "section", "article", "header", "footer", "li", "td", "th":
		lines = 1
	}
	if lines > 0 {
		w.boundary(lines)
	}
	w.children(n)
	if lines > 0 {
		w.boundary(lines)
	}
}

func mailLink(value string) string {
	value = strings.TrimSpace(value)
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return value
}
