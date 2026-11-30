package dsh

import (
	"maps"
	"math/rand/v2"
	"testing"
)

func TestProcessDiscoveryPreservesOwnership(t *testing.T) {
	// The oracle is the previous fixed-point algorithm. Include independent
	// groups, reparented remembered children, absent/reused parents and cycles.
	rng := rand.New(rand.NewPCG(17, 91))
	for sample := range 300 {
		table := map[int]processIdentity{}
		owned := map[int]processIdentity{}
		for pid := 1; pid <= 180; pid++ {
			if rng.IntN(12) == 0 {
				continue
			}
			row := processIdentity{pid: pid, parent: rng.IntN(190), group: pid, started: "live"}
			table[pid] = row
			if rng.IntN(10) == 0 {
				owned[pid] = row
				if rng.IntN(3) == 0 {
					row.started = "reused"
					table[pid] = row
				}
			}
		}
		expected := maps.Clone(owned)
		for changed := true; changed; {
			changed = false
			for pid, row := range table {
				if _, ok := expected[pid]; ok {
					continue
				}
				owner, ok := expected[row.parent]
				parent, live := table[row.parent]
				if ok && live && owner.started == parent.started {
					expected[pid] = row
					changed = true
				}
			}
		}
		discoverProcessDescendants(table, owned)
		if !maps.Equal(owned, expected) {
			t.Fatalf("sample %d: ownership differs from identity-checked closure", sample)
		}
	}
}

func TestProcessDiscoveryDoesNotAdoptReusedParent(t *testing.T) {
	table := map[int]processIdentity{10: {pid: 10, started: "root"}, 20: {pid: 20, parent: 10, started: "replacement"}, 30: {pid: 30, parent: 20, started: "child"}, 40: {pid: 40, parent: 10, started: "new sibling"}, 50: {pid: 50, parent: 40, started: "grandchild"}}
	owned := map[int]processIdentity{10: table[10], 20: {pid: 20, started: "old"}, 60: {pid: 60, parent: 1, started: "remembered"}}
	discoverProcessDescendants(table, owned)
	if _, ok := owned[30]; ok {
		t.Fatal("adopted a reused parent's child")
	}
	if owned[50] != table[50] || owned[20].started != "old" || owned[60].started != "remembered" {
		t.Fatal("lost sibling discovery or existing identities")
	}
}
