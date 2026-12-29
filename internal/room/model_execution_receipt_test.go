package room

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestModelPreparedReceiptPreservesAuditAndRejectsUnmigrated(t *testing.T) {
	catalog := modelTestCatalog()
	entry := catalog.Entries[0]
	credentials, err := newModelCredentials(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: "/fixture-dsh"})
	result.Identity.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64)}
	receipt := probedModelValidation(entry, result)
	receipt.ExecutionRuntime.Execution.RuntimeSHA256 = strings.Repeat("b", 64)
	receipt.ExecutionRuntime.Execution.CompatibilitySHA256 = strings.Repeat("c", 64)
	if _, err := receipt.executionRuntime(); err != nil {
		t.Fatal("prepared receipt still needs a legacy proof", err)
	}
	reused := receipt
	reused.EntryID = "renamed"
	reused.Revision++
	if _, err := reused.executionRuntime(); err != nil {
		t.Fatal("catalog projection changed identity association", err)
	}
	broken := receipt
	broken.Result.Identity = cloneModelRuntime(receipt.Result.Identity)
	broken.Result.Identity.Execution.RuntimeSHA256 = "invalid"
	if _, err := broken.executionRuntime(); err == nil {
		t.Fatal("projection masked corrupt original evidence")
	}
	broken = receipt
	runtime := cloneModelRuntime(*receipt.ExecutionRuntime)
	runtime.BinaryArgs = []string{"changed"}
	broken.ExecutionRuntime = &runtime
	if _, err := broken.executionRuntime(); err == nil {
		t.Fatal("projection bypassed program association")
	}
	current := cloneModelRuntime(*receipt.ExecutionRuntime)
	current.Agent = dsh.Artifact{}
	receipt.ExecutionRuntime = nil
	if err := saveModelValidation(credentials.dir, receipt); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(credentials.dir), "model-validations", entry.executionDigest()+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := &modelExecution{Catalog: catalog, Credentials: credentials, Validations: map[string]modelValidation{entry.ID: receipt}}
	inspect := func(context.Context, dsh.Options) (dsh.RuntimeIdentity, error) { return current, nil }
	profile := dshProfile{BinaryPath: "/fixture-dsh"}
	if err := e.prepareRuntimes(t.Context(), []dshProfile{profile}, nil, agent.ExecutionBinding{}, inspect); err != nil {
		t.Fatal(err)
	}
	if _, err := e.projectValidation(profile, entry, receipt); err == nil {
		t.Fatal("unmigrated receipt admitted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !reflect.DeepEqual(before, after) || e.Validations[entry.ID].ExecutionRuntime != nil {
		t.Fatal("preparation rewrote legacy evidence", err)
	}
}
