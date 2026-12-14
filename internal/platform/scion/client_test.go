package scion

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestReadRepositoryUsesLiveDirectoryAndExactIdentity(t *testing.T) {
	const name = "OpenCSG/scion-team/scion"
	for _, tc := range []struct {
		name      string
		repos     []map[string]any
		truncated bool
		want      RepositoryEvidence
	}{
		{"readable", []map[string]any{{"name": name}}, false, RepositoryEvidence{Name: name, Created: 100}},
		{"truncated with exact match", []map[string]any{{"name": name}, {"name": name + "-other"}}, true, RepositoryEvidence{Name: name, Created: 100}},
		{"prefix only", []map[string]any{{"name": name + "-other"}}, false, RepositoryEvidence{}},
		{"missing", nil, false, RepositoryEvidence{}},
		{"archived", []map[string]any{{"name": name, "archived": true}}, false, RepositoryEvidence{}},
		{"deleted", []map[string]any{{"name": name, "deleted_at_ms": 101}}, false, RepositoryEvidence{}},
		{"invalid identity", []map[string]any{{"name": name, "created_at_ms": 0}}, false, RepositoryEvidence{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			run := func(_ context.Context, _ QueryScope, args ...string) ([]byte, error) {
				calls++
				if !reflect.DeepEqual(args, []string{"--json", "repo", "ls", "--limit", "100", "--", name}) {
					t.Fatalf("requires only a live directory read: %v", args)
				}
				rows := []map[string]any{}
				for _, fields := range tc.repos {
					row := map[string]any{"schema": "scion.cli.repo/v1", "created_at_ms": 100}
					for k, v := range fields {
						row[k] = v
					}
					rows = append(rows, row)
				}
				return json.Marshal(map[string]any{"schema": "scion.cli.repos/v1", "repos": rows, "truncated": tc.truncated})
			}
			got, err := ReadRepository(t.Context(), run, QueryScope{}, name)
			if got != tc.want || (err == nil) != tc.want.Valid() || calls != 1 {
				t.Fatal(got, err, calls)
			}
		})
	}
	denied := errors.New("denied")
	if _, err := ReadRepository(t.Context(), func(context.Context, QueryScope, ...string) ([]byte, error) {
		return nil, denied
	}, QueryScope{}, name); !errors.Is(err, denied) {
		t.Fatal("lost transport failure", err)
	}
}

func TestNativeErrorCodeDiscardsRemoteText(t *testing.T) {
	for _, tc := range []struct {
		exit int
		raw  string
		want string
	}{
		{5, `{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":5,"error":"PRIVATE_REMOTE_TEXT"}`, "permission_denied"},
		{5, `{"schema":"other","reason":"PERMISSION_DENIED","exit_code":5}`, "native_exit_5"},
		{5, `{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":1}`, "native_exit_5"},
		{5, `{"schema":"scion.cli.error/v1","reason":"OTHER","exit_code":5}`, "native_exit_5"},
		{1, `{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":5}`, "native_exit_1"},
		{5, `PRIVATE_REMOTE_TEXT`, "native_exit_5"},
	} {
		if got := NativeErrorCode(tc.exit, []byte(tc.raw)); got != tc.want {
			t.Fatal(got, tc.want)
		}
	}
}
