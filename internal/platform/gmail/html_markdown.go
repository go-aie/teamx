package gmail

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// Only generated Markdown leaves this converter. External text is escaped and
// links are validated; HTML, CSS and remote resources never reach the renderer.
func htmlMarkdown(source string) (string, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	var out mailMarkdown
	out.node(doc)
	return out.String(), nil
}

type mailMarkdown struct {
	strings.Builder
	space, leadingSpace bool
	breaks              int
}

func (w *mailMarkdown) boundary(lines int) {
	w.space = false
	w.breaks = max(w.breaks, lines)
}

func (w *mailMarkdown) raw(s string) {
	if s == "" {
		return
	}
	if w.Len() > 0 {
		if w.breaks > 0 {
			w.WriteString(strings.Repeat("\n", w.breaks))
		} else if w.space {
			w.WriteByte(' ')
		}
	} else if w.space {
		w.leadingSpace = true
	}
	w.breaks, w.space = 0, false
	w.WriteString(s)
}

func (w *mailMarkdown) text(s string) {
	for _, r := range s {
		if unicode.IsSpace(r) {
			w.space = true
		} else if !unicode.IsControl(r) {
			w.raw(escapeMailMarkdown(string(r)))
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

func (w *mailMarkdown) children(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		w.node(c)
	}
}

func (w *mailMarkdown) node(n *html.Node) {
	if n.Type == html.TextNode {
		w.text(n.Data)
		return
	}
	if n.Type != html.ElementNode {
		w.children(n)
		return
	}
	if strings.EqualFold(htmlAttr(n, "aria-hidden"), "true") || hiddenMailNode(n) {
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
		// Keep meaningful alternatives without turning images into requests or
		// newsletter icons into repeated body text.
		if alt := htmlAttr(n, "alt"); alt != "" && !decorativeMailImage(n, alt) {
			w.space = true
			w.text(alt)
			w.space = true
		}
		return
	case "a":
		var label mailMarkdown
		label.children(n)
		text := label.String()
		href := mailLink(htmlAttr(n, "href"))
		if text == "" {
			// Empty/image-only links are usually layout or tracking elements.
			return
		} else if href != "" {
			text = "[" + strings.ReplaceAll(text, "\n", " ") + "](<" + markdownMailURL(href) + ">)"
		}
		w.space = w.space || label.leadingSpace
		w.raw(text)
		w.space = label.space
		return
	case "b", "strong", "i", "em", "s", "del", "strike":
		var inline mailMarkdown
		inline.children(n)
		if text := inline.String(); text != "" {
			marker := "**"
			if n.Data == "i" || n.Data == "em" {
				marker = "*"
			} else if n.Data == "s" || n.Data == "del" || n.Data == "strike" {
				marker = "~~"
			}
			w.space = w.space || inline.leadingSpace
			w.raw(marker + text + marker)
			w.space = inline.space
		}
		return
	case "code":
		text := mailCodeText(n)
		if text != "" {
			fence := mailCodeFence(text, 1)
			w.raw(fence + " " + strings.ReplaceAll(text, "\n", " ") + " " + fence)
		}
		return
	case "h1", "h2", "h3", "h4", "h5", "h6":
		var heading mailMarkdown
		heading.children(n)
		w.boundary(2)
		if text := heading.String(); text != "" {
			w.raw(strings.Repeat("#", int(n.Data[1]-'0')) + " " + strings.ReplaceAll(text, "\n", " "))
		}
		w.boundary(2)
		return
	case "blockquote":
		var quote mailMarkdown
		quote.children(n)
		w.boundary(2)
		w.raw("> " + strings.ReplaceAll(quote.String(), "\n", "\n> "))
		w.boundary(2)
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
			var item mailMarkdown
			item.children(c)
			if text := item.String(); text != "" {
				prefix := "- "
				if n.Data == "ol" {
					prefix = strconv.Itoa(index) + ". "
				}
				w.raw(prefix + strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", len(prefix))))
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
				var cell mailMarkdown
				cell.children(c)
				values = append(values, strings.NewReplacer("\n\n", "; ", "\n", "; ").Replace(cell.String()))
			}
			w.raw(strings.Join(values, " | "))
		}
		w.boundary(1)
		return
	case "pre":
		w.boundary(2)
		text := strings.TrimRight(mailCodeText(n), "\r\n")
		fence := mailCodeFence(text, 3)
		w.raw(fence + "\n" + text + "\n" + fence)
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

var mailMarkdownEscaper = strings.NewReplacer(
	"\\", "\\\\", "&", "&amp;", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]",
	"<", "\\<", ">", "\\>", "`", "\\`", "#", "\\#", "-", "\\-", "+", "\\+",
	"!", "\\!", "|", "\\|", ".", "\\.", ":", "\\:", "(", "\\(", ")", "\\)", "~", "\\~", "=", "\\=", "@", "＠",
)

func escapeMailMarkdown(text string) string { return mailMarkdownEscaper.Replace(text) }

func plainMailMarkdown(text string) string {
	// Plain MIME siblings must remain literal when combined with Markdown.
	text = strings.ReplaceAll(text, "\x00", "�")
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	for i, line := range lines {
		lines[i] = escapeMailMarkdown(strings.TrimSpace(line))
	}
	return strings.Join(lines, "\n")
}

// The converter emits links and code as complete constructs. Never cut inside
// them: a split tracking URL would become visible, and an open code fence could
// consume the truncation notice. Escapes/entities are also kept whole.
func boundedMailMarkdown(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	if limit < 3 {
		return "", true
	}
	suffix := "…"
	if limit >= 5 {
		// A blank line keeps the notice outside a just-closed code block.
		suffix = "\n\n…"
	}
	budget := limit - len(suffix)
	end := 0
	for end < len(text) {
		next := end
		switch text[end] {
		case '\\':
			_, size := utf8.DecodeRuneInString(text[end+1:])
			next += 1 + size
		case '[':
			// Text brackets are escaped, so an unescaped '[' starts a link.
			next = mailMarkdownLinkEnd(text, end)
		case '`':
			length := 1
			for end+length < len(text) && text[end+length] == '`' {
				length++
			}
			if close := strings.Index(text[end+length:], text[end:end+length]); close >= 0 {
				next = end + length + close + length
				if next > budget {
					fence := text[end : end+length]
					separator := " "
					continuation := ""
					if strings.HasPrefix(text[end+length:], "\n") {
						separator = "\n"
						// Lists/quotes add a prefix to every line of a pre block.
						prefix := text[strings.LastIndexByte(text[:end], '\n')+1 : end]
						continuation = strings.Map(func(r rune) rune {
							if r == '>' {
								return r
							}
							return ' '
						}, prefix)
					}
					available := budget - end - 2*length - 2 - len(continuation)
					if available > 0 {
						content := strings.TrimPrefix(text[end+length:next-length], separator)
						content = strings.TrimRight(truncateUTF8(content, available), "\n")
						return text[:end] + fence + separator + content + separator + continuation + fence + suffix, true
					}
				}
			}
		case '&':
			if strings.HasPrefix(text[end:], "&amp;") {
				next += 5
			}
		}
		if next == end {
			_, size := utf8.DecodeRuneInString(text[end:])
			next += size
		}
		if next > budget {
			break
		}
		end = next
	}
	return strings.TrimRight(text[:end], " \n\t") + suffix, true
}

func mailMarkdownLinkEnd(text string, start int) int {
	for i := start + 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '`':
			length := 1
			for i+length < len(text) && text[i+length] == '`' {
				length++
			}
			if close := strings.Index(text[i+length:], text[i:i+length]); close >= 0 {
				i += length + close + length - 1
			}
		case ']':
			if strings.HasPrefix(text[i:], "](<") {
				if tail := strings.Index(text[i+3:], ">)"); tail >= 0 {
					return i + 3 + tail + 2
				}
			}
		}
	}
	return start
}

func markdownMailURL(href string) string {
	// Angle-delimited destinations preserve parentheses; escape only characters
	// that could end the destination or be consumed as Markdown escapes.
	return strings.NewReplacer("<", "%3C", ">", "%3E", "\\", "%5C").Replace(href)
}

func hiddenMailNode(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "hidden" {
			return true
		}
	}
	for _, rule := range strings.Split(strings.ToLower(htmlAttr(n, "style")), ";") {
		key, value, _ := strings.Cut(rule, ":")
		key, value = strings.TrimSpace(key), strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		if key == "display" && value == "none" || key == "visibility" && value == "hidden" || key == "mso-hide" && value == "all" {
			return true
		}
	}
	return false
}

func decorativeMailImage(n *html.Node, alt string) bool {
	for _, key := range []string{"width", "height"} {
		if size, err := strconv.Atoi(htmlAttr(n, key)); err == nil && size <= 1 {
			return true
		}
	}
	alt = strings.ToLower(strings.TrimSpace(alt))
	return alt == "icon" || alt == "logo" || alt == "avatar" || strings.HasSuffix(alt, " icon") || strings.HasSuffix(alt, " logo") || strings.HasSuffix(alt, " avatar")
}

func mailCodeText(n *html.Node) string {
	var out strings.Builder
	var collect func(*html.Node)
	collect = func(c *html.Node) {
		if c.Type == html.ElementNode {
			switch c.Data {
			case "script", "style", "iframe", "object", "svg", "math", "template":
				return
			}
		}
		if c.Type == html.TextNode {
			out.WriteString(strings.ReplaceAll(c.Data, "\x00", "�"))
		}
		for child := c.FirstChild; child != nil; child = child.NextSibling {
			collect(child)
		}
	}
	collect(n)
	return out.String()
}

func mailCodeFence(text string, minimum int) string {
	longest, run := 0, 0
	for _, r := range text {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", max(minimum, longest+1))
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
