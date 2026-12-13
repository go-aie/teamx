package scion

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codetiming"
)

func TestCodeTimingNativeReview(t *testing.T) {
	var out bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	for _, enabled := range []string{"0", "1"} {
		t.Setenv("TEAMX_COLLABORATION_TIMING", enabled)
		f := newNativeReviewFixture(t)
		ctx := codetiming.Start(t.Context(), "assignment1", 2, "review")
		_, err := f.a.Create(ctx, f.q)
		codetiming.End(ctx, err)
		if err != nil {
			t.Fatal(err)
		}
		if enabled == "0" && out.Len() != 0 {
			t.Fatal("unexpected timing")
		}
	}
	got := out.String()
	for _, key := range []string{"assignment=assignment1", "stage=review", "kind=write", "kind=verify operation=review_status", "kind=verify operation=review_show", "operation=branch", "elapsed="} {
		if !strings.Contains(got, key) {
			t.Fatalf("missing %s: %s", key, got)
		}
	}
	for _, pair := range []string{"write_source branch", "write_receipt review_show", "write_receipt branch"} {
		purpose, op, _ := strings.Cut(pair, " ")
		count := 0
		for _, line := range strings.Split(got, "\n") {
			if strings.Contains(line, "purpose="+purpose+" ") && strings.Contains(line, "operation="+op+" ") {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected one %s: %s", pair, got)
		}
	}
	for _, secret := range []string{"private-run", "original-create", "epics/one", "fencing-token"} {
		if strings.Contains(got, secret) {
			t.Fatal("native arguments logged")
		}
	}
}
