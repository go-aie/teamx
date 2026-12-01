package room

import (
	"github.com/go-aie/teamx/internal/platform/lark"
	"strings"
	"testing"
)

func TestPlatformOperationSummariesDescribeOnlyBusinessOutcomes(t *testing.T) {
	for _, provider := range []string{"lark", "gitlab"} {
		platform := map[string]string{"lark": "飞书", "gitlab": "GitLab "}[provider]
		for _, intent := range []string{"connect", "authorize"} {
			step := "连接"
			if intent == "authorize" {
				step = "补权"
			}
			for _, status := range []string{"completed", "cancelled", "expired", "failed", "unknown"} {
				t.Run(provider+"/"+intent+"/"+status, func(t *testing.T) {
					op := platformConnectOperation{Input: platformConnectInput{Provider: provider, Intent: intent, Name: "private-name", AccountUsername: "private-user"}, Status: status, Connection: onboardingStep{Status: "connected"}}
					got := connectResultSummary(op)
					want := platform + step + map[string]string{"cancelled": "已取消", "expired": "已过期", "unknown": "结果待确认"}[status]
					if status == "completed" {
						want = platform + "账号已连接"
						if intent == "authorize" {
							want = platform + "账号补权已完成"
						}
					}
					if status == "failed" {
						want = platform + "账号" + step + "失败"
					}
					if got != want || strings.Contains(got, "private") {
						t.Fatal(got, want)
					}
					if status == "completed" {
						op.Connection.Status = "unknown"
						if strings.Contains(connectResultSummary(op), "已连接") {
							t.Fatal("unverified connection shown as success")
						}
					}
				})
			}
		}
	}
	for _, tc := range []struct{ provider, kind, object string }{
		{"lark", "account", "飞书账号"}, {"lark", "groups", "飞书群"},
		{"gitlab", "account", "GitLab 账号"}, {"gitlab", "projects", "GitLab 项目"},
		{"scion", "account", "Scion 账号"}, {"scion", "repositories", "Scion 仓库"},
	} {
		// Provider and object are adjacent in Chinese, with a space after Latin names.
		object := tc.object
		for _, status := range []string{"completed", "cancelled", "expired"} {
			s := platformSelection{Input: platformSelectionInput{Provider: tc.provider, Kind: tc.kind}, Status: status, Chats: selectionChats([]lark.Chat{{ID: "private-chat", Name: "private-group"}}), Draft: platformSelectionDraft{Name: "private-name", ProjectPath: "private-project", ChatIDs: []string{"private-chat"}}}
			got := selectionTestSummary(s)
			want := "已选择 " + object
			if status != "completed" {
				want = object + "选择" + map[string]string{"cancelled": "已取消", "expired": "已过期"}[status]
			}
			if tc.kind == "groups" && status == "completed" {
				want = "已选择 1 个飞书群"
			}
			if got != want || strings.Contains(got, "private") || strings.Contains(got, "通知") {
				t.Fatal(got, want)
			}
		}
	}
}
