package scion

import (
	"context"
	"encoding/json"
	"flag"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func selection() *platforms.Selection {
	return &platforms.Selection{ConfigureDraftFlags: configureRepositoryDraft, ValidInput: validSelectionInput, ValidDraft: validSelectionDraft, ValidResult: validSelectionResult,
		Summary: func(s platforms.SelectionEvidence) string {
			return platforms.SelectionOutcome(s, "Scion ", map[string]string{"account": "账号", "repositories": "仓库"}[s.Input.Kind])
		},
		Bind: platforms.BindSelectionQuery, Timeout: 30 * time.Second, Target: true}
}
func validText(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }
func validSelectionInput(in platforms.SelectionInput) bool {
	if in.Context != nil {
		return false
	}
	if in.Provider != "scion" {
		return false
	}
	if in.Kind == "repositories" {
		return in.Origin == "" && tool.OpaqueID(in.PlatformID) && in.PlatformVersion > 0 && scion.ValidRepositorySearch(in.Query)
	}
	if in.Kind != "account" || in.PlatformID != "" || in.PlatformVersion != 0 || in.Query != "" {
		return false
	}
	if in.Origin == "" {
		return true
	}
	_, normalized, err := registry.Normalize("Scion", in.Origin)
	return err == nil && normalized == in.Origin
}

func validSelectionDraft(in platforms.SelectionInput, d platforms.SelectionDraft) bool {
	if d.Native != nil {
		return false
	}
	if d.Workspace != nil && (in.Kind != "repositories" || d.Workspace.Version == 0) {
		return false
	}
	if len(d.ChatIDs) != 0 || d.GroupMessageMode != "" || d.ProjectID != 0 || d.ProjectPath != "" || d.EventsFilter != nil {
		return false
	}
	if in.Kind == "repositories" {
		return d.PlatformID == "" && d.PlatformVersion == 0 && d.Name == "" && validRepository(d.Repository)
	}
	return d.Repository == nil && len(d.Name) <= 128 && (d.Name == "" || validText(d.Name)) && (d.PlatformID == "" && d.PlatformVersion == 0 || tool.OpaqueID(d.PlatformID) && d.PlatformVersion > 0)
}

func validSelectionResult(s platforms.SelectionEvidence) bool {
	if s.Project != nil || len(s.Chats) != 0 {
		return false
	}
	if s.Status != "completed" {
		return true
	}
	if !s.Account.Valid() || s.Account.Provider != "scion" {
		return false
	}
	if s.Input.Kind == "account" {
		return s.Draft.PlatformID != "" && (s.Input.Origin == "" || s.Account.Instance == s.Input.Origin) && validText(s.Draft.Name)
	}
	return s.Draft.Repository != nil
}

func validRepository(raw *json.RawMessage) bool {
	if raw == nil {
		return true
	}
	var repository scion.RepositoryEvidence
	return platforms.DecodeSelectionValue(*raw, &repository) && repository.Valid()
}
func (a Accounts) SelectionQuery(ctx context.Context, access platforms.SelectionAccess, q platforms.SelectionQuery) (platforms.SelectionQueryResult, error) {
	var result platforms.SelectionQueryResult
	if access.Execute == nil || access.Account.CLIProfile == nil {
		return result, registry.ErrRequest
	}
	// The core closure captures the admitted owner/target/account. Native queries
	// can neither replace that scope nor acquire another account.
	run := func(ctx context.Context, _ scion.QueryScope, args ...string) ([]byte, error) {
		return access.Execute(ctx, args...)
	}
	account := access.Account
	scope := scion.QueryScope{Owner: access.Owner, Target: access.Target, Binding: scion.Binding{PlatformID: account.PlatformID, Generation: account.Generation, Account: account.Identity, CredentialVersion: account.CredentialVersion, Fingerprint: account.CredentialFingerprint}, Profile: *account.CLIProfile, PlatformVersion: account.PlatformVersion}
	if q.Submit {
		var expected scion.RepositoryEvidence
		if q.Draft.Repository == nil || !platforms.DecodeSelectionValue(*q.Draft.Repository, &expected) || !expected.Valid() {
			return result, registry.ErrRequest
		}
		repository, err := scion.ReadRepository(ctx, run, scope, expected.Name)
		if err != nil {
			return result, err
		}
		if repository != expected {
			return result, registry.ErrConflict
		}
	} else {
		page, err := a.ListRepositories(ctx, run, scope, q.Query, q.PageToken)
		if err != nil {
			return result, err
		}
		result.Candidates = page
	}
	return result, nil
}

func validMemberAccount(a registry.Account) bool {
	return a.Identity.Provider == "scion" && a.Identity.Valid() && a.CLIProfile != nil
}

func configureRepositoryDraft(f *flag.FlagSet) func() *json.RawMessage {
	var repository scion.RepositoryEvidence
	var raw *json.RawMessage
	f.Func("repository", "exact Scion repository name", func(v string) error { repository.Name = v; raw = platforms.SelectionValue(repository); return nil })
	f.Func("repository-created-at-ms", "observed Scion repository creation identity", func(v string) error {
		var err error
		repository.Created, err = strconv.ParseInt(v, 10, 64)
		raw = platforms.SelectionValue(repository)
		return err
	})
	return func() *json.RawMessage { return raw }
}
