// Command baseline measures the existing Prepare/Process path without modifying it.
package main

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func main() {
	var input struct {
		Root, Native, Wrapper, Origin, ScanDir string
		Samples                                int
	}
	if json.NewDecoder(os.Stdin).Decode(&input) != nil || input.Samples < 2 || input.Samples > 20 {
		os.Exit(2)
	}
	if input.ScanDir != "" {
		// Same WalkDir + regular-file Info operations as the current policy's
		// admission scan; this is a cost sample, not full policy acceptance.
		for sample := 0; sample < input.Samples; sample++ {
			count := 0
			start := time.Now()
			err := filepath.WalkDir(input.ScanDir, func(_ string, entry fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				count++
				if entry.Type().IsRegular() {
					_, err = entry.Info()
				}
				return err
			})
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"sample": sample, "entries": count, "ok": err == nil, "elapsed_ms": float64(time.Since(start).Microseconds()) / 1000})
		}
		return
	}
	profile := platform.CLIProfile{Version: 1, Brand: "scion", CLIVersion: scion.CLIVersion, Profile: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Executable: input.Native}
	profileDir := filepath.Join(input.Root, "scion-profiles", profile.Profile)
	if os.MkdirAll(profileDir, 0700) != nil {
		os.Exit(2)
	}
	data, _ := json.Marshal(map[string]string{input.Origin: "r0-synthetic-token"})
	if os.WriteFile(filepath.Join(profileDir, "credentials.json"), data, 0600) != nil {
		os.Exit(2)
	}
	expected := platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "scion", Instance: input.Origin}, ID: platform.ExternalID{Namespace: "scion:subject", Value: "r0-fixture-user"}}
	// Alternate modes on the same host and target; sample 0 is process-cold,
	// not an assertion that the kernel page cache was dropped.
	for sample := 0; sample < input.Samples; sample++ {
		for _, mode := range []string{"wrapper", "native", "direct"} {
			tracePath := filepath.Join(filepath.Dir(input.Native), "trace")
			before, _ := os.ReadFile(tracePath)
			d := scion.Definition(input.Native)
			d.ProcessEnvironment = []string{"PATH=/usr/bin:/bin", "TEAMX_SCN_BIN=" + input.Native}
			// The SRT enclosure supplies its actual proxies. Retain those explicit
			// execution inputs just as the service's selected environment does.
			for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "NO_PROXY", "no_proxy"} {
				if value, ok := os.LookupEnv(key); ok {
					d.ProcessEnvironment = append(d.ProcessEnvironment, key+"="+value)
				}
			}
			if mode == "wrapper" {
				d.Executable = input.Wrapper
				d.Dependencies = []tool.ExecutableDependency{{Name: "scn", OverrideEnvironment: "TEAMX_SCN_BIN"}}
			}
			process := tool.Process{Definition: d, Output: io.Discard, Error: io.Discard, TempRoot: input.Root}
			process.Prepare = func(ctx context.Context, private string) (map[string]string, error) {
				return scion.Prepare(ctx, input.Root, input.Origin, profile, expected, private, d)
			}
			if mode == "direct" {
				process.Prepare = nil
				process.Values = scion.Values(input.Origin, filepath.Join(profileDir, "credentials.json"))
			}
			start := time.Now()
			code := process.Run(context.Background(), []string{"--json", "repo", "ls"})
			elapsed := float64(time.Since(start).Microseconds()) / 1000
			after, _ := os.ReadFile(tracePath)
			counts := map[string]int{}
			for _, name := range strings.Fields(string(after[len(before):])) {
				counts[name]++
			}
			_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"mode": mode, "sample": sample, "exit_code": code, "elapsed_ms": elapsed, "native_invocations": counts})
		}
	}
}
