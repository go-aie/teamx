package gmail

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func nativeMail(t *testing.T, text string) nativeMessage {
	t.Helper()
	var m nativeMessage
	if e := json.Unmarshal([]byte(mailJSON("ab", "cd", text)), &m); e != nil {
		t.Fatal(e)
	}
	return m
}
func TestMIMEPlainAlternativeHTMLAndAttachmentBoundaries(t *testing.T) {
	n := nativeMail(t, "")
	plain := *nativeMail(t, "plain").Payload
	htmlPart := *nativeMail(t, `<style>hidden</style><p>Hello &amp; world</p><script>steal()</script><img src="https://remote.test/tracker"><a href="javascript:x">safe text</a>`).Payload
	htmlPart.MIME = "text/html"
	n.Payload.MIME = "multipart/alternative"
	n.Payload.Parts = []part{htmlPart, plain}
	m, e := normalize(n)
	if e != nil || m.Body != "plain" || !m.Complete {
		t.Fatal(m, e)
	}
	n.Payload.Parts = []part{htmlPart}
	m, e = normalize(n)
	if e != nil || strings.Contains(m.Body, "hidden") || strings.Contains(m.Body, "steal") || strings.Contains(m.Body, "remote.test") || !strings.Contains(m.Body, "Hello & world") || !strings.Contains(m.Body, "safe text") {
		t.Fatal(m, e)
	}
	attachment := part{MIME: "application/pdf", Filename: "untrusted.pdf"}
	attachment.Body.AttachmentID = "never-fetch"
	attachment.Body.Size = 44
	n.Payload.MIME = "multipart/mixed"
	n.Payload.Parts = []part{plain, attachment}
	m, e = normalize(n)
	if e != nil || len(m.Attachments) != 1 || m.AttachmentsRead || m.Body != "plain" || !m.Complete {
		t.Fatal(m, e)
	}
}
func TestMIMECharsetEncodingAndTruncationAreExplicit(t *testing.T) {
	n := nativeMail(t, "")
	n.Payload.Headers = append(n.Payload.Headers, Header{Name: "Content-Type", Value: "text/plain; charset=iso-8859-1"})
	n.Payload.Body.Data = base64.RawURLEncoding.EncodeToString([]byte{0xe9})
	n.Payload.Body.Size = 1
	m, e := normalize(n)
	if e != nil || m.Body != "é" || !m.Complete {
		t.Fatal(m, e)
	}
	n.Payload.Headers[1].Value = "text/plain; charset=unknown-made-up"
	m, e = normalize(n)
	if e != nil || m.Complete || m.Reasons[0] != "unsupported_charset" {
		t.Fatal(m, e)
	}
	n = nativeMail(t, "abc")
	n.Payload.Body.Data = "%%%"
	m, e = normalize(n)
	if e != nil || m.Complete || m.Reasons[0] != "unsupported_encoding" {
		t.Fatal(m, e)
	}
	n = nativeMail(t, strings.Repeat("界", MaxBodyBytes))
	m, e = normalize(n)
	if e != nil || m.Complete || len(m.Body) > MaxBodyBytes || !utf8.ValidString(m.Body) || m.Reasons[0] != "body_truncated" {
		t.Fatal(len(m.Body), e, m.Reasons)
	}
	n = nativeMail(t, "")
	n.Payload.Body.AttachmentID = "body-remote"
	m, e = normalize(n)
	if e != nil || m.Complete || m.Reasons[0] != "body_not_inline" {
		t.Fatal(m, e)
	}
}
