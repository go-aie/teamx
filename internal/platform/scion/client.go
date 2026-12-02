package scion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/go-aie/teamx/internal/platform/scion/settings"

	"github.com/go-aie/teamx/internal/platform/notification"
)

const MaxDiscoveryLimit = 2000
const MaxNotificationOutput = 8 << 20

type RepositoryEvidence = settings.RepositoryEvidence

func validInstance(s string) bool       { return settings.ValidInstance(s) }
func validRepository(s string) bool     { return settings.ValidRepository(s) }
func validRepositoryPart(s string) bool { return settings.ValidRepositoryPart(s) }
func NormalizeRepository(origin, value string) (string, error) {
	return settings.NormalizeRepository(origin, value)
}

// NativeExecute is bounded, account-pinned transport, supplied by the application.
type NativeExecute func(context.Context, QueryScope, ...string) ([]byte, error)
type Issue struct {
	Schema  string `json:"schema"`
	Repo    string `json:"repo"`
	Number  int64  `json:"number"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Author  string `json:"author"`
	State   string `json:"state"`
	Created int64  `json:"created_at_ms"`
	Updated int64  `json:"updated_at_ms"`
}

func (i Issue) Valid() bool {
	return i.Schema == "scion.cli.issue/v1" && validRepository(i.Repo) && i.Number > 0 && i.Title != "" && i.Author != "" && i.State == "open" && i.Created > 0 && i.Updated >= i.Created
}
func ReadRepository(ctx context.Context, run NativeExecute, q QueryScope, name string) (RepositoryEvidence, error) {
	if !validRepository(name) {
		return RepositoryEvidence{}, notification.ErrRequest
	}
	// scn 0.1.13's repo info always includes deleted repositories, which
	// requires Admin. The live directory uses Read and returns the same stable
	// identity. Match the exact name, never another repository sharing its prefix.
	page, err := ListRepositories(ctx, run, q, name, "")
	if err != nil {
		return RepositoryEvidence{}, err
	}
	for _, repo := range page.Repositories {
		if repo.Name == name {
			return repo.RepositoryEvidence, nil
		}
	}
	return RepositoryEvidence{}, errors.New("repository_unavailable")
}
func readIssues(ctx context.Context, run NativeExecute, q QueryScope, repo string, limit int) ([]Issue, bool, int, error) {
	b, e := run(ctx, q, "--json", "--repo", repo, "issue", "ls", "--state", "open", "--limit", strconv.Itoa(limit))
	if e != nil {
		return nil, false, len(b), e
	}
	var list struct {
		Schema    string
		Repo      string
		Issues    *[]Issue
		Truncated *bool
	}
	if json.Unmarshal(b, &list) != nil || list.Schema != "scion.cli.issue-list/v1" || list.Repo != repo || list.Issues == nil || list.Truncated == nil || len(*list.Issues) > limit {
		return nil, false, len(b), errors.New("invalid_response")
	}
	seen := map[int64]bool{}
	for _, i := range *list.Issues {
		if !i.Valid() || i.Repo != repo || seen[i.Number] {
			return nil, false, len(b), errors.New("invalid_response")
		}
		seen[i.Number] = true
	}
	return *list.Issues, *list.Truncated, len(b), nil
}
func issueURL(instance, repo string, number int64) string {
	return fmt.Sprintf("%s/%s/issues/%d", instance, repo, number)
}
