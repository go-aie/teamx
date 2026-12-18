package codex

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const pythonFramework = "/Library/Developer/CommandLineTools/Library/Frameworks/Python3.framework"
const pythonBin = pythonFramework + "/Versions/Current/bin"

// The macOS /usr/bin/python3 launcher needs developer-tool discovery outside
// the sandbox. Use only the framework already readable by the worker.
func pythonConfig() string {
	return strings.Replace(config, `PATH = "/usr/bin:/bin"`, `PATH = "`+pythonBin+`:/usr/bin:/bin"`, 1)
}

func newSessionConfig() string {
	if runtime.GOOS == "darwin" {
		path, err := filepath.EvalSymlinks(pythonBin + "/python3")
		if err == nil && strings.HasPrefix(path, pythonFramework+"/") {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
				return pythonConfig()
			}
		}
	}
	return config
}

// Freeze PATH by the saved digest, including sessions created before discovery.
func validConfigDigest(digest string) bool {
	return digest == hashText(config) || runtime.GOOS == "darwin" && digest == hashText(pythonConfig())
}

func (w *worker) usesFrameworkPython() bool {
	return runtime.GOOS == "darwin" && w.v.ConfigDigest == hashText(pythonConfig())
}

func probePython(s *server) (bool, error) {
	// Ignore the project, user site and startup hooks even in a populated workspace.
	args := []string{"python3", "-I", "-S", "-B", "-c", "import unittest"}
	var result struct{ ExitCode *int }
	if err := s.call("command/exec", object{"command": args, "permissionProfile": "worker", "timeoutMs": 5000}, &result); err != nil {
		return false, err
	}
	if result.ExitCode == nil {
		return false, errors.New("missing Python sandbox probe result")
	}
	return *result.ExitCode == 0, nil
}
