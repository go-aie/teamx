package lark

import (
	"context"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/attachment"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func discoverImages(saved string, source platform.SourceRef) platforms.ImageReferences {
	found := lark.FindNotificationImages(saved, source, lark.MaxImageReferences)
	result := platforms.ImageReferences{References: found.References, Omitted: found.Omitted}
	for _, image := range found.Images {
		result.Images = append(result.Images, platforms.SavedImage{Path: lark.ImagePrefix + image.Key, Identity: source.Reference.Target.ID.Value + "/" + image.Key, Supported: true, Positions: image.Positions})
	}
	return result
}

func attachmentApplication() *platforms.AttachmentApplication {
	return &platforms.AttachmentApplication{
		Discover: discoverImages,
		Match: func(saved string, source platform.SourceRef, path string, _ bool) bool {
			for _, image := range discoverImages(saved, source).Images {
				if image.Supported && image.Path == path {
					return true
				}
			}
			return false
		},
		Account: func(state notification.State, source platform.SourceRef, host platforms.AttachmentAccountHost) (registry.Account, error) {
			s, ok := platforms.NotificationNative(state).(lark.State)
			if !ok || s.Retired || source.Provider != "lark" || source.Channel != "messages" || source.Instance != s.Binding.Account.Instance || source.Reference.RecipientID != s.Binding.Account.ID || source.Reference.AccountTenant != s.Binding.Account.Tenant {
				return registry.Account{}, host.Identity
			}
			account, err := host.Lookup(s.Binding.PlatformID)
			binding := lark.Binding{PlatformID: account.PlatformID, Generation: account.Generation, Account: account.Identity, CredentialVersion: account.CredentialVersion, Fingerprint: account.CredentialFingerprint}
			if err != nil || account.CLIProfile == nil || binding != s.Binding {
				return registry.Account{}, host.Conflict
			}
			return account, nil
		},
		Download: func(ctx context.Context, host platforms.AttachmentHost, source platform.SourceRef, path string, limits attachment.ImageLimits) ([]byte, string, error) {
			r, ok := host.Runtime.Native.(*ConnectionRuntime)
			if !ok || r == nil || host.Account.CLIProfile == nil || !strings.HasPrefix(path, lark.ImagePrefix) {
				return nil, "", attachment.ErrUnavailable
			}
			client, err := r.clients.New(*host.Account.CLIProfile)
			if err != nil {
				return nil, "", err
			}
			return client.Image(ctx, host.Account.Identity, source, strings.TrimPrefix(path, lark.ImagePrefix), limits)
		},
	}
}
