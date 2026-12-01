package dsh

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestProcessTableContainsCaller(t *testing.T) {
	table, err := processTable()
	if err != nil {
		t.Fatal(err)
	}
	group, err := syscall.Getpgid(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	self, ok := table[os.Getpid()]
	if !ok || self.pid != os.Getpid() || self.parent != os.Getppid() || self.group != group || self.started == "" {
		t.Fatal("ps lost caller identity", self)
	}
}

func TestProcessTableParsing(t *testing.T) {
	for _, whitespace := range []string{" ", "\t", "\r\t ", "\u2003"} {
		t.Run(fmt.Sprintf("separator_%q", whitespace), func(t *testing.T) {
			line := strings.Join([]string{"10", "1", "10", "Sat", "Oct", "31", "14:00:01", "2026"}, whitespace)
			table, err := parseProcessTable("\n\t\n" + whitespace + line + whitespace)
			if err != nil || len(table) != 1 || table[10] != (processIdentity{10, 1, 10, "Sat Oct 31 14:00:01 2026"}) {
				t.Fatal("identity or whitespace normalization changed", table, err)
			}
		})
	}
	for _, input := range []string{"", "\n \t\r\n", strings.Repeat("\n", 5000)} {
		if table, err := parseProcessTable(input); err != nil || len(table) != 0 {
			t.Fatal("blank snapshot", table, err)
		}
	}
	valid := "10 1 10 Sat Oct 31 14:00:01 2026\n"
	for _, bad := range []string{
		"11 10 11 Sat Oct 31 14:00:02", // missing field
		"11 10 11 Sat Oct 31 14:00:02 2026 extra",
		"bad 10 11 Sat Oct 31 14:00:02 2026",
		"11 bad 11 Sat Oct 31 14:00:02 2026",
		"11 10 bad Sat Oct 31 14:00:02 2026",
		"999999999999999999999999999999 10 11 Sat Oct 31 14:00:02 2026",
	} {
		if table, err := parseProcessTable(valid + bad); err == nil || table != nil {
			t.Fatal("invalid row returned a trusted partial table", table, err)
		}
	}
	table, err := parseProcessTable(valid + "11 10 11 Sat Oct 31 14:00:01 2026\n11 1 11 Sat Oct 31 14:00:02 2026\n")
	if err != nil || len(table) != 2 || table[11].parent != 1 || table[11].started != "Sat Oct 31 14:00:02 2026" {
		t.Fatal("latest identity not retained", table, err)
	}
}

func BenchmarkProcessTableParsing(b *testing.B) {
	for _, rows := range []int{350, 4096} {
		b.Run(fmt.Sprintf("rows%d", rows), func(b *testing.B) {
			var text strings.Builder
			for pid := 1; pid <= rows; pid++ {
				fmt.Fprintf(&text, " %d %d %d Sat Oct 31 14:00:01 2026\n", pid, pid/2, pid)
			}
			input := text.String()
			b.ReportAllocs()
			b.SetBytes(int64(len(input)))
			for b.Loop() {
				table, err := parseProcessTable(input)
				if err != nil || len(table) != rows {
					b.Fatal(len(table), err)
				}
			}
		})
	}
}

func BenchmarkProcessTableCollection(b *testing.B) {
	b.ReportAllocs()
	rows := 0
	for b.Loop() {
		table, err := processTable()
		if err != nil || len(table) == 0 {
			b.Fatal("ps collection failed", err)
		}
		rows += len(table)
	}
	b.ReportMetric(float64(rows)/float64(b.N), "rows/op")
}
