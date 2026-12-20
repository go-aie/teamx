package architecture_test

import (
	"os/exec"
	"strings"
	"testing"
)

// Check selectable entry closures separately: the default executable imports
// several native adapters and cannot demonstrate a provider-free core.
func TestCollaborationSelectedPlatformClosures(t *testing.T) {
	for _, tc := range []struct {
		entry string
		scion bool
	}{
		{"./boot", false},
		{"./internal/app/localtasks", false},
		{"./internal/room", false},
		{"./builtin/platforms/scion", true},
		{"./builtin/platforms/gitlab", false},
		{"./builtin/platforms/lark", false},
	} {
		t.Run(tc.entry, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", tc.entry)
			cmd.Dir = "../.."
			b, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			deps := strings.Split(strings.TrimSpace(string(b)), "\n")
			native, application, contract := false, false, false
			for _, dep := range deps {
				native = native || dep == "github.com/go-aie/teamx/internal/platform/scion"
				application = application || dep == "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
				contract = contract || dep == "github.com/go-aie/teamx/internal/app/collaboration/taskapi"
			}
			if native != tc.scion || application != tc.scion || tc.scion && !contract {
				t.Fatalf("entry %s: native=%v application=%v taskapi=%v", tc.entry, native, application, contract)
			}
		})
	}
}
