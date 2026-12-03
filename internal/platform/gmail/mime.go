package gmail

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"github.com/go-aie/teamx/internal/platform"
	"io"
	"mime"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type part struct {
	MIME     string   `json:"mimeType"`
	Filename string   `json:"filename"`
	Headers  []Header `json:"headers"`
	Body     struct {
		Size         int    `json:"size"`
		Data         string `json:"data"`
		AttachmentID string `json:"attachmentId"`
	} `json:"body"`
	Parts []part `json:"parts"`
}
type nativeMessage struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	HistoryID    string   `json:"historyId"`
	LabelIDs     []string `json:"labelIds"`
	InternalDate string   `json:"internalDate"`
	Snippet      string   `json:"snippet"`
	Payload      *part    `json:"payload"`
}
type Attachment struct {
	Filename string `json:"filename,omitempty"`
	MIME     string `json:"mimeType"`
	Size     int    `json:"size"`
}
type Message struct {
	ID              string                  `json:"id"`
	ThreadID        string                  `json:"threadId"`
	HistoryID       string                  `json:"historyId"`
	LabelIDs        []string                `json:"labelIds"`
	InternalDate    string                  `json:"internalDate"`
	Snippet         string                  `json:"snippet,omitempty"`
	Headers         []Header                `json:"headers"`
	Body            string                  `json:"body"`
	BodyFormat      string                  `json:"body_format"`
	Attachments     []Attachment            `json:"attachments"`
	AttachmentsRead bool                    `json:"attachments_read"`
	Complete        bool                    `json:"complete"`
	Reasons         []string                `json:"reasons,omitempty"`
	Target          platform.TargetIdentity `json:"target"`
}

func appendUnique(a []string, s string) []string {
	for _, v := range a {
		if v == s {
			return a
		}
	}
	return append(a, s)
}
func header(p part, name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}
func normalize(n nativeMessage) (Message, error) {
	date, dateErr := strconv.ParseInt(n.InternalDate, 10, 64)
	if dateErr != nil || date < 0 {
		return Message{}, failure("invalid_response")
	}
	if !validMessageID(n.ID) || !validMessageID(n.ThreadID) || n.Payload == nil || n.InternalDate == "" || len(n.Snippet) > 16384 {
		return Message{}, failure("invalid_response")
	}
	m := Message{ID: n.ID, ThreadID: n.ThreadID, HistoryID: n.HistoryID, LabelIDs: n.LabelIDs, InternalDate: n.InternalDate, Snippet: n.Snippet, Headers: []Header{}, Attachments: []Attachment{}, BodyFormat: "text/plain", Complete: true}
	size := 0
	for _, h := range n.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "subject", "from", "to", "cc", "date", "message-id", "reply-to":
			size += len(h.Name) + len(h.Value)
			if size > 64<<10 {
				return Message{}, failure("invalid_response")
			}
			value, e := new(mime.WordDecoder).DecodeHeader(h.Value)
			if e != nil {
				value = h.Value
			}
			m.Headers = append(m.Headers, Header{Name: h.Name, Value: value})
		}
	}
	count := 0
	var walk func(part, int) (string, []string)
	walk = func(p part, depth int) (string, []string) {
		count++
		if depth > 32 || count > 2048 {
			return "", []string{"mime_limit"}
		}
		typ := strings.ToLower(p.MIME)
		if typ == "" {
			return "", []string{"unsupported_mime"}
		}
		if p.Filename != "" || strings.HasPrefix(strings.ToLower(header(p, "Content-Disposition")), "attachment") || (!strings.HasPrefix(typ, "text/") && !strings.HasPrefix(typ, "multipart/")) {
			m.Attachments = append(m.Attachments, Attachment{Filename: p.Filename, MIME: p.MIME, Size: p.Body.Size})
			return "", nil
		}
		if strings.HasPrefix(typ, "multipart/") {
			var texts []string
			var reasons []string
			if typ == "multipart/alternative" {
				// Prefer a complete plain representation; HTML is fallback only.
				order := make([]part, 0, len(p.Parts))
				for _, v := range p.Parts {
					if strings.EqualFold(v.MIME, "text/plain") {
						order = append(order, v)
					}
				}
				for _, v := range p.Parts {
					if !strings.EqualFold(v.MIME, "text/plain") {
						order = append(order, v)
					}
				}
				chosen := ""
				for _, v := range order {
					text, why := walk(v, depth+1)
					if chosen == "" && text != "" && len(why) == 0 {
						chosen = text
					}
					if text != "" {
						texts = append(texts, text)
					}
					for _, s := range why {
						reasons = appendUnique(reasons, s)
					}
				}
				if chosen != "" {
					return chosen, nil
				}
				if len(texts) > 0 {
					return texts[0], reasons
				}
				return "", reasons
			}
			for _, v := range p.Parts {
				text, why := walk(v, depth+1)
				if text != "" {
					texts = append(texts, text)
				}
				for _, s := range why {
					reasons = appendUnique(reasons, s)
				}
			}
			return strings.Join(texts, "\n"), reasons
		}
		if typ != "text/plain" && typ != "text/html" {
			return "", []string{"unsupported_mime"}
		}
		if p.Body.AttachmentID != "" {
			return "", []string{"body_not_inline"}
		}
		encoding := strings.ToLower(strings.TrimSpace(header(p, "Content-Transfer-Encoding")))
		switch encoding {
		case "", "base64", "quoted-printable", "7bit", "8bit", "binary":
		default:
			return "", []string{"unsupported_encoding"}
		}
		decoder := base64.RawURLEncoding
		if strings.Contains(p.Body.Data, "=") {
			decoder = base64.URLEncoding
		}
		b, e := decoder.DecodeString(p.Body.Data)
		if e != nil {
			return "", []string{"unsupported_encoding"}
		}
		if p.Body.Size < 0 || p.Body.Size != len(b) {
			return "", []string{"body_size_mismatch"}
		}
		ct := header(p, "Content-Type")
		if ct == "" {
			ct = typ
		}
		_, params, e := mime.ParseMediaType(ct)
		if e != nil {
			return "", []string{"unsupported_encoding"}
		}
		cs := strings.ToLower(params["charset"])
		if cs != "" && cs != "utf-8" && cs != "us-ascii" {
			enc, _ := charset.Lookup(cs)
			if enc == nil {
				return "", []string{"unsupported_charset"}
			}
			b, e = io.ReadAll(io.LimitReader(enc.NewDecoder().Reader(bytes.NewReader(b)), MaxResponseBytes+1))
			if e != nil || len(b) > MaxResponseBytes {
				return "", []string{"unsupported_encoding"}
			}
		} else if !utf8.Valid(b) || cs == "us-ascii" && !ascii(b) {
			return "", []string{"unsupported_encoding"}
		}
		text := string(b)
		if typ == "text/html" {
			text = htmlText(text)
		}
		return text, nil
	}
	m.Body, m.Reasons = walk(*n.Payload, 0)
	if len(m.Body) > MaxBodyBytes {
		m.Body = m.Body[:MaxBodyBytes]
		for !utf8.ValidString(m.Body) {
			m.Body = m.Body[:len(m.Body)-1]
		}
		m.Reasons = appendUnique(m.Reasons, "body_truncated")
	}
	m.Complete = len(m.Reasons) == 0
	return m, nil
}
func ascii(b []byte) bool {
	for _, c := range b {
		if c > 127 {
			return false
		}
	}
	return true
}
func htmlText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	blocked := ""
	depth := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if blocked != "" {
				if t.Data == blocked && tt == html.StartTagToken {
					depth++
				}
				continue
			}
			switch t.Data {
			case "script", "style", "head", "iframe", "object", "svg", "template":
				if tt == html.StartTagToken {
					blocked = t.Data
					depth = 1
				}
			case "br", "p", "div", "li", "tr", "h1", "h2", "h3":
				b.WriteByte('\n')
			}
		case html.EndTagToken:
			t := z.Token()
			if blocked != "" && t.Data == blocked {
				depth--
				if depth == 0 {
					blocked = ""
				}
			} else if blocked == "" {
				switch t.Data {
				case "p", "div", "li", "tr":
					b.WriteByte('\n')
				}
			}
		case html.TextToken:
			if blocked == "" {
				fmt.Fprint(&b, string(z.Text()))
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
