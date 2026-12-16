package collaboration

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The seed belongs to the test process, not the first test that uses it. It is
// populated once and read only afterwards, including across -count runs.
var preparationGitSeedRoot string

var preparationGitSeed = sync.OnceValues(func() (struct{ base, tip string }, error) {
	var seed struct{ base, tip string }
	bare := filepath.Join(preparationGitSeedRoot, "remote.git")
	dir := filepath.Join(preparationGitSeedRoot, "worker")
	run := func(args ...string) (string, error) {
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git %v: %s: %w", args, out, err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	for _, args := range [][]string{{"init", "--bare", bare}, {"clone", bare, dir}} {
		if _, err := run(args...); err != nil {
			return seed, err
		}
	}
	git := func(commands ...[]string) error {
		for _, args := range commands {
			if _, err := run(append([]string{"-C", dir}, args...)...); err != nil {
				return err
			}
		}
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, "base.txt"), []byte("base\n"), 0600); err != nil {
		return seed, err
	}
	if err := git(
		[]string{"config", "user.name", "Fixture"},
		[]string{"config", "user.email", "fixture@example.test"},
		[]string{"switch", "-c", "main"},
		[]string{"add", "."},
		[]string{"commit", "-m", "base"},
		[]string{"push", "origin", "main"},
		[]string{"branch", "epics/unique"},
		[]string{"push", "origin", "epics/unique"},
	); err != nil {
		return seed, err
	}
	var err error
	seed.base, err = run("-C", dir, "rev-parse", "HEAD")
	if err != nil {
		return seed, err
	}
	if err := os.WriteFile(filepath.Join(dir, "tip-only.txt"), []byte("newer clone tip\n"), 0600); err != nil {
		return seed, err
	}
	if err := git([]string{"add", "."}, []string{"commit", "-m", "newer tip"}); err != nil {
		return seed, err
	}
	seed.tip, err = run("-C", dir, "rev-parse", "HEAD")
	return seed, err
})

func TestMain(m *testing.M) {
	var err error
	preparationGitSeedRoot, err = os.MkdirTemp("", "teamx-preparation-git-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(preparationGitSeedRoot); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func TestPreparationGitIsolation(t *testing.T) {
	d, _ := codePolicyFixture()
	peer := newPreparationGit(t, d.CodePolicy.Bindings.Repository.Repository)
	t.Run("mutate-and-clean-up", func(t *testing.T) {
		g := newPreparationGit(t, peer.ref)
		g.git("config", "user.name", "Changed fixture")
		if err := os.WriteFile(filepath.Join(g.dir, "base.txt"), []byte("changed\n"), 0600); err != nil {
			t.Fatal(err)
		}
		g.git("add", ".")
		g.git("commit", "-m", "isolated change")
		g.git("push", "origin", "HEAD:refs/heads/main", "HEAD:refs/heads/only-here")
		g.git("push", "origin", "--delete", "epics/unique")
	})
	// A pre-existing peer and a later copy must both retain the initial state,
	// even after the mutated copy and its remote have been removed.
	for _, g := range []*preparationGit{peer, newPreparationGit(t, peer.ref)} {
		if got := g.git("remote", "get-url", "origin"); got != filepath.Join(filepath.Dir(g.dir), "remote.git") {
			t.Fatalf("origin escaped the fixture: %s", got)
		}
		if g.git("config", "user.name") != "Fixture" || g.git("status", "--porcelain") != "" || g.git("branch", "--show-current") != "main" {
			t.Fatal("workspace or config changed")
		}
		if g.git("rev-parse", "HEAD") != g.tip || g.git("rev-parse", "HEAD^") != g.base || g.git("rev-list", "--count", "HEAD") != "2" {
			t.Fatal("initial history changed")
		}
		if g.git("ls-remote", "--heads", "origin") != g.base+"\trefs/heads/epics/unique\n"+g.base+"\trefs/heads/main" {
			t.Fatal("remote refs changed")
		}
		if b, err := os.ReadFile(filepath.Join(g.dir, "base.txt")); err != nil || string(b) != "base\n" {
			t.Fatal("worktree file changed", string(b), err)
		}
	}
}
