// Build the opt-in command acceptance descriptor from an already extracted,
// protected release. This utility neither installs nor changes a service.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/internal/agent/srt"
)

func main() {
	if len(os.Args) != 4 {
		panic("usage: command_config RELEASE PROTECTED_HELPER_DIR PRIVATE_TEST_ROOT")
	}
	release, helper, private := os.Args[1], os.Args[2], os.Args[3]
	if helper != filepath.Join(release, "bin") {
		panic("command helper must be in the protected release bin directory")
	}
	config, err := srt.InstalledConfig(release, []string{private}, []string{"https://scion.invalid"})
	if err != nil {
		panic(err)
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		panic(err)
	}
	fmt.Println(string(data))
}
