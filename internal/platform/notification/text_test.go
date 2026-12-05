package notification

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQuoteExcerptRetainsBudgetAndTruncationEvidence(t *testing.T) {
	for _, body := range []string{strings.Repeat("长", 1000), strings.Repeat("![](*)", 600), strings.Repeat("line\n", 600)} {
		got := QuoteExcerpt(body, 2048, false)
		if len(got) > 2048 || !utf8.ValidString(got) || !strings.HasSuffix(got, "> "+TruncatedBodyNotice) {
			t.Fatal("excerpt lost its budget or notice", len(got), got)
		}
	}
	if got := QuoteExcerpt("short upstream excerpt", 2048, true); !strings.Contains(got, "short upstream excerpt") || !strings.HasSuffix(got, TruncatedBodyNotice) {
		t.Fatal(got)
	}
	for _, body := range []string{"", "unchanged…", "![screenshot](/uploads/path.png)", "```\ncode\n```"} {
		if got := QuoteExcerpt(body, 2048, false); got != Quote(body, 2048) {
			t.Fatal("untruncated body changed", got)
		}
	}
}

func TestBodyExcerptKeepsExplicitEvidenceAndExistingNotices(t *testing.T) {
	for _, body := range []string{strings.Repeat("长", 1000), strings.Repeat("line\n", 600)} {
		got, truncated := BodyExcerpt(body, 2048, false)
		if !truncated || len(got) > 2048 || !utf8.ValidString(got) || !strings.HasSuffix(got, TruncatedBodyNotice) || strings.Count(got, TruncatedBodyNotice) != 1 {
			t.Fatal("excerpt lost its budget or notice", len(got), got)
		}
	}
	for _, body := range []string{"unchanged…", "source mentions " + TruncatedBodyNotice} {
		if got, truncated := BodyExcerpt(body, 2048, false); truncated || got != body {
			t.Fatal("inferred truncation from external text", got)
		}
	}
	existing := "> shortened\n> " + TruncatedBodyNotice + "\n[内容不完整：body_truncated]"
	if got, truncated := BodyExcerpt(existing, 2048, true); !truncated || got != existing {
		t.Fatal("rewrote an existing notice", got)
	}
}
