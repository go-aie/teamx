package gmail

import (
	"bytes"
	"encoding/base64"
	"github.com/go-aie/teamx/internal/platform"
	"io"
	"mime"
	"strconv"
	"strings"
	"unicode/utf8"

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

// mailBody carries the format of the selected representation through nested MIME.
type mailBody struct {
	text, format string
	reasons      []string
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
	for _, id := range n.LabelIDs {
		if !labelText(id, 256) || strings.TrimSpace(id) != id {
			return Message{}, failure("invalid_response")
		}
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
	var walk func(part, int) mailBody
	walk = func(p part, depth int) mailBody {
		count++
		if depth > 32 || count > 2048 {
			return mailBody{reasons: []string{"mime_limit"}}
		}
		typ := strings.ToLower(p.MIME)
		if typ == "" {
			return mailBody{reasons: []string{"unsupported_mime"}}
		}
		if p.Filename != "" || strings.HasPrefix(strings.ToLower(header(p, "Content-Disposition")), "attachment") || (!strings.HasPrefix(typ, "text/") && !strings.HasPrefix(typ, "multipart/")) {
			m.Attachments = append(m.Attachments, Attachment{Filename: p.Filename, MIME: p.MIME, Size: p.Body.Size})
			return mailBody{}
		}
		if strings.HasPrefix(typ, "multipart/") {
			var bodies []mailBody
			var reasons []string
			for _, v := range p.Parts {
				body := walk(v, depth+1)
				if strings.TrimSpace(body.text) != "" {
					bodies = append(bodies, body)
				}
				for _, reason := range body.reasons {
					reasons = appendUnique(reasons, reason)
				}
			}
			if typ == "multipart/alternative" {
				// Prefer complete HTML-derived Markdown, including HTML inside
				// multipart/related; use plain text when HTML is unavailable.
				for _, format := range []string{"text/markdown", "text/plain"} {
					for _, body := range bodies {
						if body.format == format && len(body.reasons) == 0 {
							return body
						}
					}
				}
				if len(bodies) > 0 {
					body := bodies[0]
					body.reasons = reasons
					return body
				}
				return mailBody{reasons: reasons}
			}
			format := "text/plain"
			for _, body := range bodies {
				if body.format == "text/markdown" {
					format = body.format
				}
			}
			var texts []string
			for _, body := range bodies {
				text := body.text
				if format == "text/markdown" && body.format != format {
					text = plainMailMarkdown(text)
				}
				texts = append(texts, text)
			}
			separator := "\n"
			if format == "text/markdown" {
				separator = "\n\n"
			}
			return mailBody{text: strings.Join(texts, separator), format: format, reasons: reasons}
		}
		if typ != "text/plain" && typ != "text/html" {
			return mailBody{reasons: []string{"unsupported_mime"}}
		}
		if p.Body.AttachmentID != "" {
			return mailBody{reasons: []string{"body_not_inline"}}
		}
		encoding := strings.ToLower(strings.TrimSpace(header(p, "Content-Transfer-Encoding")))
		switch encoding {
		case "", "base64", "quoted-printable", "7bit", "8bit", "binary":
		default:
			return mailBody{reasons: []string{"unsupported_encoding"}}
		}
		decoder := base64.RawURLEncoding
		if strings.Contains(p.Body.Data, "=") {
			decoder = base64.URLEncoding
		}
		b, e := decoder.DecodeString(p.Body.Data)
		if e != nil {
			return mailBody{reasons: []string{"unsupported_encoding"}}
		}
		if p.Body.Size < 0 || p.Body.Size != len(b) {
			return mailBody{reasons: []string{"body_size_mismatch"}}
		}
		ct := header(p, "Content-Type")
		if ct == "" {
			ct = typ
		}
		_, params, e := mime.ParseMediaType(ct)
		if e != nil {
			return mailBody{reasons: []string{"unsupported_encoding"}}
		}
		cs := strings.ToLower(params["charset"])
		if cs != "" && cs != "utf-8" && cs != "us-ascii" {
			enc, _ := charset.Lookup(cs)
			if enc == nil {
				return mailBody{reasons: []string{"unsupported_charset"}}
			}
			b, e = io.ReadAll(io.LimitReader(enc.NewDecoder().Reader(bytes.NewReader(b)), MaxResponseBytes+1))
			if e != nil || len(b) > MaxResponseBytes {
				return mailBody{reasons: []string{"unsupported_encoding"}}
			}
		} else if !utf8.Valid(b) || cs == "us-ascii" && !ascii(b) {
			return mailBody{reasons: []string{"unsupported_encoding"}}
		}
		text, format := string(b), "text/plain"
		if typ == "text/html" {
			format = "text/markdown"
			text, e = htmlMarkdown(text)
			if e != nil {
				return mailBody{reasons: []string{"invalid_html"}}
			}
		}
		return mailBody{text: text, format: format}
	}
	body := walk(*n.Payload, 0)
	m.Body, m.Reasons = body.text, body.reasons
	if body.format != "" {
		m.BodyFormat = body.format
	}
	if len(m.Body) > MaxBodyBytes {
		if m.BodyFormat == "text/markdown" {
			m.Body, _ = boundedMailMarkdown(m.Body, MaxBodyBytes)
		} else {
			m.Body = truncateUTF8(m.Body, MaxBodyBytes)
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
