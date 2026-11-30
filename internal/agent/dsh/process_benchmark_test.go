package dsh

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

// A fixed host table and ownership set isolate discovery cost from ps startup
// and parsing. Actual runtime/ps costs are measured separately in opt-in tests.
func BenchmarkProcessSnapshot(b *testing.B) {
	for _, depth := range []int{0, 8, 128} {
		b.Run(fmt.Sprintf("host4096/depth%d", depth), func(b *testing.B) {
			table := map[int]processIdentity{}
			for pid := 1; pid <= 4096; pid++ {
				table[pid] = processIdentity{pid: pid, parent: 1, group: pid, started: "host"}
			}
			table[1] = processIdentity{pid: 1, started: "host"}
			table[10] = processIdentity{pid: 10, parent: 1, group: 10, started: "root"}
			for n := 0; n < depth; n++ {
				pid := 100 + n
				parent := pid - 1
				if n == 0 {
					parent = 10
				}
				table[pid] = processIdentity{pid: pid, parent: parent, group: pid, started: "tool"}
			}
			p := &process{cmd: &exec.Cmd{Process: &os.Process{Pid: 10}}, groupSeen: true, waitDone: make(chan struct{}), inspect: func() (map[int]processIdentity, error) { return table, nil }}
			b.ReportAllocs()
			for b.Loop() {
				p.owned = map[int]processIdentity{10: table[10]}
				live, err := p.snapshot()
				if err != nil || len(live) != depth+1 {
					b.Fatal("discovery", len(live), err)
				}
			}
		})
	}
}
