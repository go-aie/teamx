package larkauth

import (
	"cmp"
	"errors"
	"slices"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

var ErrToolConfiguration = errors.New("invalid Lark tool configuration")

func DefaultActionGrants(caps platform.ReferenceCapabilities) []tool.ActionGrant {
	grants := []tool.ActionGrant{}
	for _, g := range []tool.ActionGrant{
		{Operation: "message.reply", TargetKind: "message", ObjectType: "message"},
		{Operation: "message.send", TargetKind: "object", ObjectType: "chat"},
		{Operation: "message.send_self", TargetKind: "object", ObjectType: "user"},
	} {
		cap, ok := caps.Actions[platform.Operation(g.Operation)]
		if ok && cap.Spec.DisabledReason == "" && cap.Spec.Operation == platform.Operation(g.Operation) && cap.Spec.TargetKind == g.TargetKind && slices.Contains(cap.Spec.ObjectTypes, g.ObjectType) {
			grants = append(grants, g)
		}
	}
	slices.SortFunc(grants, func(a, b tool.ActionGrant) int {
		if n := cmp.Compare(a.Operation, b.Operation); n != 0 {
			return n
		}
		if n := cmp.Compare(a.TargetKind, b.TargetKind); n != 0 {
			return n
		}
		return cmp.Compare(a.ObjectType, b.ObjectType)
	})
	return slices.Compact(grants)
}

func normalizeGrants(grants []tool.ActionGrant) []tool.ActionGrant {
	grants = slices.Clone(grants)
	slices.SortFunc(grants, func(a, b tool.ActionGrant) int {
		if n := cmp.Compare(a.Operation, b.Operation); n != 0 {
			return n
		}
		if n := cmp.Compare(a.TargetKind, b.TargetKind); n != 0 {
			return n
		}
		return cmp.Compare(a.ObjectType, b.ObjectType)
	})
	return slices.Compact(grants)
}

func ToolGrantPlan(caps platform.ReferenceCapabilities, binding tool.Binding, actions []string, old *tool.Binding) ([]tool.ActionGrant, []tool.ActionGrant, error) {
	defaults := DefaultActionGrants(caps)
	requested := defaults
	if len(actions) > 0 {
		requested = nil
		for _, op := range actions {
			found := false
			for _, g := range defaults {
				if g.Operation == op {
					requested = append(requested, g)
					found = true
					break
				}
			}
			if !found {
				return nil, nil, ErrToolConfiguration
			}
		}
	}
	if binding.ActionAuthorization != nil {
		requested = binding.ActionAuthorization.Grants
	}
	requested = normalizeGrants(requested)
	grants := slices.Clone(requested)
	if binding.ActionAuthorization == nil && old != nil && old.ActionAuthorization != nil {
		grants = append(grants, old.ActionAuthorization.Grants...)
	}
	grants = normalizeGrants(grants)
	for _, g := range grants {
		cap, ok := caps.Actions[platform.Operation(g.Operation)]
		if !ok || cap.Spec.DisabledReason != "" || g.TargetKind != cap.Spec.TargetKind || !slices.Contains(cap.Spec.ObjectTypes, g.ObjectType) {
			return nil, nil, ErrToolConfiguration
		}
	}
	if !(&tool.ActionAuthorization{Version: 1, Revision: 1, Grants: grants}).Valid() {
		return nil, nil, ErrToolConfiguration
	}
	return requested, grants, nil
}
