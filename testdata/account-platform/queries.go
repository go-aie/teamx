package accountplatform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/platform"
	"github.com/go-aie/teamx/platform/account"
)

// Query declarations deliberately have no Selection, tools, Sources or Input.
// They are also compiled verbatim in the independent author module.
func QueryExtension(origin, executable string) extension.Extension {
	return extension.Extension{Name: "account-queries", Accounts: []account.Declaration{HTTPQueryDeclaration(origin), CLIQueryDeclaration(executable)}}
}

type ItemQueryRequest struct {
	account.QueryIdentity
	PlatformID      string `json:"platform_id"`
	PlatformVersion uint64 `json:"platform_version"`
	Query           string `json:"query,omitempty"`
	PageToken       string `json:"page_token,omitempty"`
}

func queryContribution(provider, operation string, run account.QueryFunc) *account.AccountQueries {
	memberPath := "/v1/platforms/" + operation
	return &account.AccountQueries{
		Operations: []account.AccountQuery{{OperationID: operation, Timeout: 2 * time.Second,
			Decode: func(raw json.RawMessage) (account.AccountQueryRequest, error) {
				var in ItemQueryRequest
				d := json.NewDecoder(bytes.NewReader(raw))
				d.DisallowUnknownFields()
				if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
					return account.AccountQueryRequest{}, errors.New("invalid_query")
				}
				q, err := itemQuery(in.Query, in.PageToken)
				return account.AccountQueryRequest{QueryIdentity: in.QueryIdentity, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, Query: q}, err
			}, MemberQuery: itemQuery,
			MemberResult: func(_ account.Account, result account.QueryResult) any { return result.Candidates },
			Bind:         func() account.QueryFunc { return run },
		}},
		Routes: []account.QueryRoute{{Method: "POST", Path: "/v1/platform/" + provider + "/" + operation, OperationID: operation, Audience: account.QueryHuman}, {Method: "POST", Path: memberPath, OperationID: operation, Audience: account.QueryMember}},
		Commands: []account.QueryCommand{{Name: operation, Path: memberPath, OperationID: operation, Help: "Usage: platforms " + operation + " --platform-id ID --platform-version VERSION [--query TEXT]\nRead the exact verified account; creates no selection or subscription.\n", Configure: func(f *flag.FlagSet) func(account.QueryIdentity) any {
			var id, query, token string
			var version uint64
			f.StringVar(&id, "platform-id", "", "Verified account ID")
			f.Uint64Var(&version, "platform-version", 0, "Observed account version")
			f.StringVar(&query, "query", "", "Bounded search (block tests cancellation)")
			f.StringVar(&token, "page-token", "", "Page token")
			return func(identity account.QueryIdentity) any {
				return struct {
					account.QueryIdentity
					Input struct {
						PlatformID      string `json:"platform_id"`
						PlatformVersion uint64 `json:"platform_version"`
					} `json:"input"`
					Query     string `json:"query,omitempty"`
					PageToken string `json:"page_token,omitempty"`
				}{identity, struct {
					PlatformID      string `json:"platform_id"`
					PlatformVersion uint64 `json:"platform_version"`
				}{id, version}, query, token}
			}
		}}},
	}
}
func itemQuery(query, token string) (account.Query, error) {
	if !slices.Contains([]string{"", "block", "overflow", "one"}, query) || token != "" {
		return account.Query{}, errors.New("invalid_query")
	}
	return account.Query{Query: query}, nil
}

func HTTPQueryDeclaration(origin string) account.Declaration {
	const provider = "controlled-http"
	auth := &account.Authorization{Origin: origin, InteractionKind: "controlled_authorization", Schema: account.OAuthSchema{ReusableRefresh: true,
		Application: func(a account.OAuthApplication) bool {
			return a.Provider == provider && a.Origin == origin && a.ClientType == "desktop" && a.ClientID == "controlled-client"
		},
		Subject:       func(s platform.ExternalID) bool { return s.Namespace == "controlled:subject" && s.Value == "alice" },
		GrantedScopes: func(scopes []string) bool { return slices.Equal(scopes, []string{"items.read"}) },
	}, ParseApplication: func(raw json.RawMessage) (account.OAuthApplication, error) {
		if string(raw) != `{"controlled":true}` {
			return account.OAuthApplication{}, errors.New("invalid_application")
		}
		return account.OAuthApplication{Provider: provider, Origin: origin, ClientType: "desktop", ClientID: "controlled-client", Scopes: []string{"items.read"}}, nil
	}, Begin: func(ctx context.Context, _ account.OAuthApplication, _ http.RoundTripper, _ string) (account.AuthorizationSession, error) {
		return account.AuthorizationSession{URL: origin + "/authorize", Wait: func() (platform.Validation, account.OAuthTokens, error) {
			if err := ctx.Err(); err != nil {
				return platform.Validation{}, account.OAuthTokens{}, err
			}
			return platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: "alice", Account: platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: provider, Instance: origin}, ID: platform.ExternalID{Namespace: "controlled:subject", Value: "alice"}}}, queryTokens(), nil
		}}, nil
	}, Refresh: func(ctx context.Context, _ account.OAuthApplication, refresh account.Secret, _ []string, _ http.RoundTripper) (account.OAuthTokens, error) {
		if err := ctx.Err(); err != nil {
			return account.OAuthTokens{}, err
		}
		if refresh.Reveal() != "controlled-refresh" {
			return account.OAuthTokens{}, platform.ErrCredential
		}
		return queryTokens(), nil
	}, RefreshOutcome: func(err error) string {
		if err != nil {
			return "reauthorization_required"
		}
		return "active"
	}, Diagnostic: func(error) string { return "reauthorization_required" }}
	return account.Declaration{Provider: provider, Connection: &account.Connection{Authorization: auth, Normalize: account.NormalizeOrigin, ValidMemberAccount: func(a account.Account) bool {
		return a.Identity.Provider == provider && a.Authorization.Provider == provider
	}, Bind: func() account.Runtime {
		return account.Runtime{AccountHTTP: func(ctx context.Context, origin string, c account.AccessCredential, t http.RoundTripper, path string, q url.Values, h http.Header, limit int64) (account.HTTPResponse, error) {
			if path != "/items" || len(h) != 0 || limit <= 0 || limit > 4096 {
				return account.HTTPResponse{}, errors.New("invalid_read")
			}
			req, err := http.NewRequestWithContext(ctx, "GET", origin+path+"?"+q.Encode(), nil)
			if err != nil {
				return account.HTTPResponse{}, err
			}
			req.Header.Set("Authorization", "Bearer "+c.Token.Reveal())
			response, err := (&http.Client{Transport: t}).Do(req)
			if err != nil {
				return account.HTTPResponse{}, err
			}
			defer response.Body.Close()
			b, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
			if err != nil {
				return account.HTTPResponse{}, err
			}
			if int64(len(b)) > limit || response.StatusCode != 200 {
				return account.HTTPResponse{}, errors.New("query_failed")
			}
			return account.HTTPResponse{Data: b, Status: response.StatusCode, Bytes: int64(len(b)), Header: response.Header}, nil
		}}
	}}, Queries: queryContribution(provider, "http-items", func(ctx context.Context, a account.QueryAccess, q account.Query) (account.QueryResult, error) {
		if a.Read == nil {
			return account.QueryResult{}, errors.New("http_unavailable")
		}
		r, err := a.Read(ctx, "/items", url.Values{"query": {q.Query}}, nil, 4096)
		if err != nil {
			return account.QueryResult{}, err
		}
		return decodeItems(r.Data)
	})}
}
func queryTokens() account.OAuthTokens {
	return account.OAuthTokens{AccessToken: account.NewSecret("controlled-access"), RefreshToken: account.NewSecret("controlled-refresh"), ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"items.read"}}
}

func CLIQueryDeclaration(executable string) account.Declaration {
	const provider = "controlled-cli"
	template := Profile(provider, "")
	template.Executable = executable
	return account.Declaration{Provider: provider, Connection: &account.Connection{Normalize: account.NormalizeOrigin, ProfileSettings: &account.ProfileSettings{Label: "Controlled CLI", Template: template}, ValidProfile: func(_ string, p platform.CLIProfile) bool {
		v := p
		v.Profile = ""
		return v == template && (p.Profile == "alice" || p.Profile == "bob")
	}, ValidMemberAccount: func(a account.Account) bool { return a.Identity.Provider == provider && a.CLIProfile != nil }, Bind: func() account.Runtime {
		return account.Runtime{
			VerifyIdentity: func(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
				return (Endpoint{Provider: provider}).Verify(ctx, origin, p)
			},
			Process: &account.Process{OutputLimit: 4096, Program: func(p platform.CLIProfile) (account.Program, error) {
				return account.Program{Executable: executable, Environment: map[string]string{"CONTROLLED_SUBJECT": "subject"}}, nil
			}, Prepare: func(ctx context.Context, a account.Account, private string) (map[string]string, error) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				if a.CLIProfile == nil || a.Identity.ID.Value != a.CLIProfile.Profile {
					return nil, platform.ErrCredential
				}
				if err := os.WriteFile(filepath.Join(private, "credential"), []byte(a.Identity.ID.Value), 0600); err != nil {
					return nil, err
				}
				return map[string]string{"subject": a.Identity.ID.Value}, nil
			}, Error: func(_ int, _ []byte, preparation error) error {
				if preparation != nil {
					return preparation
				}
				return errors.New("query_failed")
			}},
		}
	}}, Queries: queryContribution(provider, "cli-items", func(ctx context.Context, a account.QueryAccess, q account.Query) (account.QueryResult, error) {
		if a.Execute == nil {
			return account.QueryResult{}, errors.New("cli_unavailable")
		}
		b, err := a.Execute(ctx, "items", q.Query)
		if err != nil {
			return account.QueryResult{}, err
		}
		return decodeItems(b)
	})}
}
func decodeItems(b []byte) (account.QueryResult, error) {
	var page struct {
		Items []string `json:"items"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&page) != nil || d.Decode(new(any)) != io.EOF || len(page.Items) > 3 {
		return account.QueryResult{}, errors.New("invalid_response")
	}
	return account.QueryResult{Candidates: page}, nil
}
