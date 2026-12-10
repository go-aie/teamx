package scion

import (
	"flag"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/scion/settings"
	"reflect"
	"strconv"
	"time"
)

func repositoryMemberApplication() *platforms.RepositoryMemberApplication {
	return &platforms.RepositoryMemberApplication{
		SelectionPatch: func(s platforms.SelectionEvidence) (*notification.RepositoryPatch, error) {
			if s.Input.Kind != "repositories" || s.Status != "completed" || !validSelectionInput(s.Input) || !validSelectionDraft(s.Input, s.Draft) || !validSelectionResult(s) {
				return nil, notification.ErrRequest
			}
			var repo scion.RepositoryEvidence
			if s.Draft.Repository == nil || !platforms.DecodeSelectionValue(*s.Draft.Repository, &repo) || !repo.Valid() {
				return nil, notification.ErrRequest
			}
			return &notification.RepositoryPatch{Repository: &repo.Name}, nil
		},
		Schema: 4, ValidPatch: settings.ValidMemberPatch, ValidReceipt: validRepositoryMemberReceipt,
		CheckBinding: func(state notification.State, a registry.Account) (bool, error) {
			s, ok := platforms.NotificationNative(state).(scion.State)
			if !ok {
				return false, notification.ErrInvalid
			}
			if s.Binding.Generation != a.Generation || s.Binding.Account != a.Identity {
				return false, &platformtools.Diagnostic{Field: "account", Message: "Scion subscription belongs to a different account", Hint: "Inspect the exact connection and subscription; the previous account's progress cannot be inherited.", Conflict: true}
			}
			return s.Binding == (scion.Binding{PlatformID: a.PlatformID, Generation: a.Generation, Account: a.Identity, CredentialVersion: a.CredentialVersion, Fingerprint: a.CredentialFingerprint}), nil
		},
		ConfigureFlags: func(f *flag.FlagSet) func() *notification.RepositoryPatch {
			var patch *settings.MemberPatch
			scionPatch := func() *settings.MemberPatch {
				if patch == nil {
					patch = &settings.MemberPatch{}
				}
				return patch
			}
			f.Func("scion-repository", "Scion: exact repository name or same-instance URL; first setup requires a repository", func(s string) error { scionPatch().Repository = &s; return nil })
			f.Func("scion-object-type", "Scion: issue only; initial range is fixed after saving", func(s string) error {
				p := scionPatch()
				if p.ObjectTypes == nil {
					p.ObjectTypes = new([]string)
				}
				*p.ObjectTypes = append(*p.ObjectTypes, s)
				return nil
			})
			f.Func("scion-interval-seconds", "Scion: discovery interval, 3–3600 seconds (default 10)", func(s string) error {
				n, e := strconv.Atoi(s)
				if e == nil {
					scionPatch().IntervalSeconds = &n
				}
				return e
			})
			f.Func("scion-backfill-seconds", "Scion: initial lookback, 0–86400 seconds; frozen once", func(s string) error {
				n, e := strconv.Atoi(s)
				if e == nil {
					scionPatch().BackfillSeconds = &n
				}
				return e
			})
			f.Func("scion-backfill-start", "Scion: initial RFC3339 start with explicit timezone; cannot be reset", func(s string) error {
				v, e := time.Parse(time.RFC3339, s)
				if e == nil {
					scionPatch().BackfillStart = &v
				}
				return e
			})
			return func() *notification.RepositoryPatch { return patch }
		},
	}
}
func validRepositoryMemberReceipt(op platforms.RepositoryMemberReceipt) bool {
	if op.Schema != 4 || op.Forbidden {
		return false
	}
	if op.Kind == "tool" {
		return op.Config == nil
	}
	if op.Config == nil {
		return op.PureToggle && !*op.Enabled && op.Status == "completed" && op.ResultStatus == "preserved" && op.ResultVersion == 0
	}
	cfg, err := settings.NormalizeConfig(*op.Config)
	return err == nil && reflect.DeepEqual(cfg, *op.Config) && cfg.PlatformID == op.PlatformID && cfg.Target == op.Target
}
