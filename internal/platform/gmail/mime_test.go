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

func TestHTMLMailTextPreservesMeaningWithoutPresentation(t *testing.T) {
	for _, tc := range []struct{ name, html, want string }{
		{"paragraphs and inline text", `<h2>Weekly update</h2><div><p>Hello <b>world</b>, <span>please</span> read.</p><p>Next&nbsp;step:<br>reply tomorrow.</p></div>`, "Weekly update\n\nHello world, please read.\n\nNext step:\nreply tomorrow."},
		{"layout whitespace", "<div>RussellLuo</div>\n  <div><span>r/GrokBot</span> <span>·</span> <span>18h ago</span></div><div><div><h3>Grok Bot</h3><p>First    post.</p></div></div>", "RussellLuo\nr/GrokBot · 18h ago\n\nGrok Bot\n\nFirst post."},
		{"links", `<p><a href="https://example.test/post?a=1&amp;b=2">Read more</a> or <a href="https://example.test">https://example.test</a>.</p>`, "Read more (https://example.test/post?a=1&b=2) or https://example.test."},
		{"lists", `<ol start="3"><li>Review <b>report</b><ul><li>Check figures</li><li>Ask Alice</li></ul></li><li>Approve</li></ol>`, "3. Review report\n  - Check figures\n  - Ask Alice\n4. Approve"},
		{"table relationships", `<table><tr><th>Item</th><th>Amount</th></tr><tr><td><p>Service</p></td><td><p>$42</p></td></tr><tr><td>Credit</td><td></td></tr></table>`, "Item | Amount\nService | $42\nCredit | "},
		{"presentation tables", `<table role="presentation"><tr><td><p>First story</p><p>Details</p></td></tr><tr><td><p>Second story</p></td></tr></table>`, "First story\n\nDetails\n\nSecond story"},
		{"nested newsletter tables", `<table><tr><td><table><tr><td><p>First story</p><p>Details</p></td></tr></table><table><tr><td><h2>Second story</h2><p>More details</p></td></tr></table></td></tr></table>`, "First story\n\nDetails\n\nSecond story\n\nMore details"},
		{"preformatted text", "<p>Log:</p><pre>one\n  two\n\nthree\n</pre><p>Done</p>", "Log:\n\none\n  two\n\nthree\n\nDone"},
		{"untrusted material", `<style>secret CSS</style><script>steal()</script><iframe>secret frame</iframe><svg><text>secret SVG</text></svg><p><a href="javascript:steal()">JS</a> <a href="data:text/html,bad">data</a> <a href="//remote.test">relative</a> <a href="https://user:password@remote.test">credentials</a><img src="https://tracker.test/pixel"><img src="cid:chart" alt="Revenue chart"></p>`, "JS data relative credentials Revenue chart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := nativeMail(t, tc.html)
			n.Payload.MIME = "text/html"
			m, err := normalize(n)
			if err != nil || !m.Complete || m.BodyFormat != "text/plain" || m.Body != tc.want {
				t.Fatalf("got %q complete=%v format=%s err=%v; want %q", m.Body, m.Complete, m.BodyFormat, err, tc.want)
			}
		})
	}
}

func TestHTMLMailTextTruncationAndParseFailureAreExplicit(t *testing.T) {
	n := nativeMail(t, "<p>"+strings.Repeat("界", MaxBodyBytes)+"</p>")
	n.Payload.MIME = "text/html"
	m, err := normalize(n)
	if err != nil || m.Complete || len(m.Body) > MaxBodyBytes || !utf8.ValidString(m.Body) || !strings.Contains(strings.Join(m.Reasons, ","), "body_truncated") {
		t.Fatalf("bytes=%d complete=%v reasons=%v err=%v", len(m.Body), m.Complete, m.Reasons, err)
	}
	n = nativeMail(t, strings.Repeat("<div>", 600)+"body")
	n.Payload.MIME = "text/html"
	m, err = normalize(n)
	if err != nil || m.Complete || !strings.Contains(strings.Join(m.Reasons, ","), "invalid_html") {
		t.Fatalf("complete=%v reasons=%v err=%v", m.Complete, m.Reasons, err)
	}
}
