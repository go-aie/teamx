package recipe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Compile representative resource candidates and exercise the actual embedded
// HTTP handler. This is resource acceptance, not a product archive smoke test.
func TestSelectedResourceHTTP(t *testing.T) {
	original := webFixture(t)
	for _, selected := range [][]string{{}, {"scion"}} {
		name := strings.Join(selected, "+")
		if name == "" {
			name = "core"
		}
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			derived, _, err := deriveResources(original, directory, selected)
			if err != nil {
				t.Fatal(err)
			}
			write := func(name string, body []byte) {
				t.Helper()
				file := filepath.Join(directory, name)
				if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, body, 0644); err != nil {
					t.Fatal(err)
				}
			}
			for name, body := range derived {
				if strings.HasPrefix(name, "internal/web/") {
					write(name, body)
				}
			}
			write("go.mod", []byte("module resourcecandidate\n\ngo 1.27\n"))
			for _, name := range []string{"handler.go", "handler_test.go"} {
				body, err := os.ReadFile(filepath.Join("../../internal/web", name))
				if err != nil {
					t.Fatal(err)
				}
				write(filepath.Join("internal/web", name), body)
			}
			command := exec.CommandContext(t.Context(), "go", "test", "./internal/web", "-count=1")
			command.Dir = directory
			command.Env = append(os.Environ(), "GOWORK=off")
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("selected HTTP candidate: %v\n%s", err, output)
			}
		})
	}
}
