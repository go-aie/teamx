package dsh

import (
	"errors"
	"testing"

	"github.com/go-aie/teamx/agent"
)

func TestBootSettlementOnlyAllowsLocalReset(t *testing.T) {
	opts := fixtureOptions(t)
	s := openFixture(t, opts)
	ref, err := readReference(opts.StateDir)
	if err != nil || ref.Boot == nil || *ref.Boot != *currentBoot() {
		t.Fatalf("missing local launch evidence: %v", err)
	}
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Simulate interruption after normal resume consumed the last close.
	opts = s.opts
	prepared, _, err := prepare(&opts, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := prepared.Close(); err != nil {
		t.Fatal(err)
	}
	ref, err = readReference(opts.StateDir)
	if err != nil || ref.Stopped || ref.Boot == nil || *ref.Boot != *currentBoot() {
		t.Fatal(err)
	}
	old := "0265A7C8-73AA-4AF3-8D43-C49034F24768"
	for _, tc := range []struct {
		name            string
		boot            *localBoot
		external, allow bool
	}{
		{"legacy", nil, false, false},
		{"same", ref.Boot, false, false},
		{"different host", &localBoot{"other", old}, false, false},
		{"placeholder", &localBoot{ref.Boot.Host, "00000000-0000-0000-0000-000000000000"}, false, false},
		{"invalid", &localBoot{ref.Boot.Host, "bad"}, false, false},
		{"external", &localBoot{ref.Boot.Host, old}, true, false},
		{"reboot", &localBoot{ref.Boot.Host, old}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := ref
			r.Boot = tc.boot
			if tc.external {
				r.Execution = &agent.ExecutionIdentity{}
			}
			if err := atomicJSON(opts.StateDir, "backend.json", r); err != nil {
				t.Fatal(err)
			}
			if err := CheckResume(opts.StateDir); !errors.Is(err, ErrRecoveryUnsupported) {
				t.Fatalf("resume: %v", err)
			}
			if err := CheckReset(opts.StateDir); (err == nil) != tc.allow {
				t.Fatalf("reset: %v", err)
			}
		})
	}
	lock, err := lockDirectory(opts.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := CheckReset(opts.StateDir); !errors.Is(err, ErrLocked) {
		t.Fatalf("locked: %v", err)
	}
}
