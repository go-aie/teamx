package types

import (
	"strings"
	"testing"
)

func TestChatQueryKeepsHumanMetadataSeparateFromMemberSelection(t *testing.T) {
	for _, q := range []ChatQuery{
		{Audience: "human", Type: "all"},
		{Audience: "human", Type: "p2p", ChatID: "oc_saved"},
		{Audience: "human", Type: "all", Query: "同事"},
		{Audience: "member", Type: "group", VerifyIDs: []string{"oc_group"}},
		{Audience: "member", Type: "p2p", VerifyIDs: []string{"oc_peer"}},
		{Audience: "member", Type: "p2p", Query: "同事"},
		{Audience: "member", Type: "p2p", PageToken: "directory-next"},
	} {
		if !q.Valid() {
			t.Fatalf("existing metadata query rejected: %#v", q)
		}
	}
	for _, q := range []ChatQuery{
		{Audience: "member", Type: "all"},
		{Audience: "member", Type: "p2p", ChatID: "oc_saved"},
		{Audience: "human", Type: "group", VerifyIDs: []string{"oc_group"}},
		{Audience: "human", Type: "all", ChatID: "oc_saved", Query: "search"},
		{Audience: "human", Type: "all", ChatID: "om_message"},
		{Audience: "member", Type: "p2p", VerifyIDs: []string{"ou_person"}},
		{Audience: "member", Type: "group", VerifyIDs: []string{"oc_group", "oc_group"}},
		{Audience: "member", Type: "p2p", Query: "同事", PageToken: "search-cannot-page"},
		{Audience: "human", Type: "all", Query: strings.Repeat("字", 51)},
		{Audience: "human", Type: "all", PageToken: "bad\npage"},
	} {
		if q.Valid() {
			t.Fatalf("unsafe metadata query admitted: %#v", q)
		}
	}
}
