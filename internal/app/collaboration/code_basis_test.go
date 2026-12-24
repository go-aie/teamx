package collaboration

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestValidateAuthorChecks(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		change                func(*taskapi.Delivery)
		malformed, incomplete bool
	}{
		{"passed", func(*taskapi.Delivery) {}, false, false},
		{"missing", func(d *taskapi.Delivery) { d.AuthorChecks = nil }, false, true},
		{"failed", func(d *taskapi.Delivery) { d.AuthorChecks[0].Result = "failed" }, false, true},
		{"optional-failed", func(d *taskapi.Delivery) {
			c := d.AuthorChecks[0]
			c.Required, c.Result = false, "failed"
			d.AuthorChecks = append(d.AuthorChecks, c)
		}, false, true},
		{"pending", func(d *taskapi.Delivery) { d.AuthorChecks[0].Result = "pending" }, false, true},
		{"optional-only", func(d *taskapi.Delivery) { d.AuthorChecks[0].Required = false }, false, true},
		{"optional-pending", func(d *taskapi.Delivery) {
			c := d.AuthorChecks[0]
			c.Required, c.Result = false, "pending"
			d.AuthorChecks = append(d.AuthorChecks, c)
		}, false, false},
		{"unverified", func(d *taskapi.Delivery) { d.Unverified = []string{"actual missing requirement"} }, false, true},
		{"wrong-commit", func(d *taskapi.Delivery) { d.AuthorChecks[0].Commit = "other" }, true, false},
		{"managed-commit", func(d *taskapi.Delivery) { d.Commit = "" }, true, false},
		{"no-evidence", func(d *taskapi.Delivery) { d.AuthorChecks[0].Evidence = nil }, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := taskapi.Delivery{Commit: "published-commit", AuthorChecks: []taskapi.AuthorCheck{{Commit: "published-commit", Description: "Check actual change", Result: "passed", Required: true, Evidence: []string{"actual check output"}}}}
			tc.change(&d)
			// A delivery may record incomplete work. Automatic handoff has the
			// additional requirement that required checks pass without failures.
			for _, requirePassed := range []bool{false, true} {
				err := validateAuthorChecks(d, requirePassed)
				var cause error
				reason := ""
				if tc.malformed {
					cause, reason = taskapi.ErrInvalid, "author_checks_invalid"
				} else if requirePassed && tc.incomplete {
					cause, reason = codeapi.ErrConflict, "author_checks_incomplete"
				}
				if cause == nil {
					if err != nil {
						t.Fatal(requirePassed, err)
					}
					continue
				}
				var diagnostic *Diagnostic
				if !errors.Is(err, cause) || !errors.As(err, &diagnostic) || diagnostic.Reason != reason {
					t.Fatal(requirePassed, err)
				}
				if d.Commit == "" && (diagnostic.Field != "author_checks[0].commit" || !strings.Contains(diagnostic.Hint, "Omit commit")) {
					t.Fatal(diagnostic)
				}
			}
		})
	}
}
