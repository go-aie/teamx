//go:build linux

package command

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Bind durable settlement to the exact reaper recorded by preparation. A
// receipt from another invocation must not release this operation's resources.
type settlementReceipt struct {
	Result
	PID       int    `json:"pid"`
	BootID    string `json:"boot_id"`
	StartTime string `json:"start_time"`
}

func processIdentity(pid int) (string, string, error) {
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", "", err
	}
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", "", err
	}
	// comm can contain spaces and closing parentheses. Fields after its final
	// closing parenthesis begin at field 3; starttime is field 22.
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return "", "", errors.New("invalid process identity")
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 20 {
		return "", "", errors.New("invalid process identity")
	}
	return strings.TrimSpace(string(boot)), fields[19], nil
}

// Recovered requires a durable reaper receipt AND absence of that exact reaper.
// A vanished PID alone is never proof that descendants or proxies settled.
// This only observes processes; explicit retry never signals a recorded PID.
func Recovered(root string, o Observation) bool {
	if o.Phase != "running" || o.PID <= 0 || o.BootID == "" || o.StartTime == "" || root == "" {
		return false
	}
	dir := filepath.Dir(o.Receipt)
	if filepath.Dir(dir) != root || !strings.HasPrefix(filepath.Base(dir), "command-recovery-") || filepath.Base(o.Receipt) != "settled.json" {
		return false
	}
	for _, path := range []string{root, dir, o.Receipt} {
		real, err := filepath.EvalSymlinks(path)
		if err != nil || real != path {
			return false
		}
		if path != o.Receipt {
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
				return false
			}
		}
	}
	info, err := os.Lstat(o.Receipt)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 4096 {
		return false
	}
	boot, start, err := processIdentity(o.PID)
	if err == nil && boot == o.BootID && start == o.StartTime {
		return false
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false
	}
	f, err := os.Open(o.Receipt)
	if err != nil {
		return false
	}
	defer f.Close()
	var r settlementReceipt
	d := json.NewDecoder(io.LimitReader(f, 4096))
	return d.Decode(&r) == nil && r.Settled && r.PID == o.PID && r.BootID == o.BootID && r.StartTime == o.StartTime && d.Decode(new(any)) == io.EOF
}
