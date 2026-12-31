package room

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fixtureBuild struct {
	sync.Once
	dir, path string
	err       error
}

var productionFixtureBuild, larkConfigurationBuild, queryHelperBuild fixtureBuild

// Only executables are shared. Each invocation still gets the caller's own
// workspace, credentials and process lifetime.
func (b *fixtureBuild) executable(t *testing.T, name, pkg string) string {
	t.Helper()
	b.Do(func() {
		started := time.Now()
		b.dir, b.err = os.MkdirTemp("", "teamx-"+name+"-*")
		if b.err != nil {
			return
		}
		b.path = filepath.Join(b.dir, name)
		data, err := exec.CommandContext(t.Context(), "go", "build", "-o", b.path, pkg).CombinedOutput()
		if err != nil {
			b.err = fmt.Errorf("build %s: %w: %s", pkg, err, data)
		}
		t.Logf("build %s: elapsed=%s", pkg, time.Since(started))
	})
	if b.err != nil {
		t.Fatal(b.err)
	}
	return b.path
}

// Native CLI integration tests share one production build. Its lifetime spans
// the entire suite, including parallel tests and their subprocess cleanup.
func productionFixtureCLI(t *testing.T) string {
	t.Helper()
	// Acceptance can exercise the exact extracted artifact against the original
	// HTTP owners. Never rebuild and silently substitute a requested candidate.
	if candidate := os.Getenv("TEAMX_TEST_CLI"); candidate != "" {
		info, err := os.Stat(candidate)
		if !filepath.IsAbs(candidate) || err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			t.Fatal("TEAMX_TEST_CLI must be an absolute executable regular file")
		}
		return candidate
	}
	return productionFixtureBuild.executable(t, "teamx", "../../cmd/teamx")
}

func TestMain(m *testing.M) {
	code := m.Run()
	for _, b := range []*fixtureBuild{&productionFixtureBuild, &larkConfigurationBuild, &queryHelperBuild} {
		if b.dir != "" {
			_ = os.RemoveAll(b.dir)
		}
	}
	os.Exit(code)
}
