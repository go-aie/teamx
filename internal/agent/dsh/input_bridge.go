package dsh

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

//go:embed input_bridge.mjs
var inputBridgePlugin []byte

// Packaged launchers are recognized by exact bytes, not shell parsing or PATH
// searches. Keep this digest aligned with packaging/dsh-launcher.
const runningInputPackagedLauncherSHA256 = "6085bdc3c9b65b8d56be0259c15828e58757c135e5fbc55595a9c0e7a1ae99ac"

// RunningInputEntry recognizes only verified DSH installations.
// Unknown layouts/versions keep ordinary Inbox delivery and scheduling.
func RunningInputEntry(opts Options) string {
	entry, _ := runningInputInstallation(opts)
	return entry
}

// Existing deployments can still reference the previous verified distribution.
// Bind the message factory to the exact CLI version that passed this check.
func runningInputInstallation(opts Options) (string, string) {
	if !opts.InputBridge {
		return "", ""
	}
	entry := opts.BinaryPath
	if len(opts.BinaryArgs) > 0 {
		entry = opts.BinaryArgs[0]
	}
	if !filepath.IsAbs(entry) {
		return "", ""
	}
	entry, err := filepath.EvalSymlinks(entry)
	if err != nil {
		return "", ""
	}
	if len(opts.BinaryArgs) == 0 && filepath.Base(entry) == "dsh" && filepath.Base(filepath.Dir(entry)) == "bin" {
		launcher, err := os.ReadFile(entry)
		if err != nil || len(launcher) > 16<<10 {
			return "", ""
		}
		digest := sha256.Sum256(launcher)
		if hex.EncodeToString(digest[:]) != runningInputPackagedLauncherSHA256 {
			return "", ""
		}
		entry = filepath.Join(filepath.Dir(filepath.Dir(entry)), "runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")
		entry, err = filepath.EvalSymlinks(entry)
		if err != nil {
			return "", ""
		}
	}
	dir := filepath.Dir(filepath.Dir(entry))
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || len(data) > 64<<10 {
		return "", ""
	}
	var pkg struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Bin     struct {
			DSH string `json:"dsh"`
		} `json:"bin"`
	}
	if json.Unmarshal(data, &pkg) != nil || pkg.Name != "@deepseek-ai/dsh" || filepath.Join(dir, pkg.Bin.DSH) != entry {
		return "", ""
	}
	switch pkg.Version {
	case "0.2.3-alpha.4", ProbeVersion:
		return entry, pkg.Version
	default:
		return "", ""
	}
}
