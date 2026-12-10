package codeapi_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestClosureGatesReportIndependentBlockersBeforeLaunch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		gates   codeapi.ClosureGates
		missing []codeapi.ClosureBlocker
	}{
		{"neither", codeapi.ClosureGates{}, []codeapi.ClosureBlocker{codeapi.MissingTargetProtection, codeapi.MissingSafeTaskCompletion}},
		{"target only", codeapi.ClosureGates{TargetProtection: true}, []codeapi.ClosureBlocker{codeapi.MissingSafeTaskCompletion}},
		{"completion only", codeapi.ClosureGates{SafeTaskCompletion: true}, []codeapi.ClosureBlocker{codeapi.MissingTargetProtection}},
		{"both", codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.gates.Check()
			if tc.missing == nil {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var blocked *codeapi.ClosureUnsupported
			if !errors.Is(err, codeapi.ErrUnsupported) || errors.Is(err, codeapi.ErrOutcomeUnknown) || !errors.As(err, &blocked) || !reflect.DeepEqual(blocked.Missing, tc.missing) {
				t.Fatalf("missing closure gates: %v", err)
			}
		})
	}
}
