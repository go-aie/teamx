package scion

import (
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"time"
)

func repositoryQueries() *platforms.AccountQueries {
	return &platforms.AccountQueries{
		Operations: []platforms.AccountQuery{{OperationID: "repositories", Timeout: 30 * time.Second, Target: true, Decode: decodeRepositories, Bind: platforms.BindAccountQuery}},
		Routes:     []platforms.QueryRoute{{Method: "POST", Path: "/v1/platform/scion/repositories", OperationID: "repositories", Audience: platforms.QueryHuman}},
	}
}
func decodeRepositories(raw json.RawMessage) (platforms.AccountQueryRequest, error) {
	var in struct {
		platforms.QueryIdentity
		PlatformID      string              `json:"platform_id"`
		PlatformVersion uint64              `json:"platform_version"`
		Target          notification.Target `json:"target"`
		Query           string              `json:"query,omitempty"`
		PageToken       string              `json:"page_token,omitempty"`
	}
	var req platforms.AccountQueryRequest
	if !platforms.DecodeSelectionValue(raw, &in) || !scion.ValidRepositorySearch(in.Query) {
		return req, registry.ErrRequest
	}
	req.QueryIdentity, req.PlatformID, req.PlatformVersion, req.Target = in.QueryIdentity, in.PlatformID, in.PlatformVersion, in.Target
	req.Query = platforms.AccountQueryInput{Query: in.Query, PageToken: in.PageToken}
	return req, nil
}
