package gitlab

import (
	"context"
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/attachment"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func attachmentApplication() *platforms.AttachmentApplication {
	return &platforms.AttachmentApplication{
		Discover: func(saved string, source platform.SourceRef) platforms.ImageReferences {
			found := gitlab.FindNotificationImages(saved, source, gitlab.MaxImageReferences)
			result := platforms.ImageReferences{References: found.References, Omitted: found.Omitted}
			for _, image := range found.Images {
				identity, _ := json.Marshal(image.Upload)
				result.Images = append(result.Images, platforms.SavedImage{Path: image.Path, Identity: string(identity), Supported: image.Supported, Positions: image.Positions})
			}
			return result
		},
		Match: func(saved string, source platform.SourceRef, path string, model bool) bool {
			upload, found := gitlab.FindUpload(saved, source, path)
			if !found || !model {
				return found
			}
			for _, image := range gitlab.FindNotificationImages(saved, source, gitlab.MaxImageReferences).Images {
				if image.Supported && image.Upload == upload {
					return true
				}
			}
			return false
		},
		Account: attachmentAccount,
		Download: func(ctx context.Context, host platforms.AttachmentHost, source platform.SourceRef, path string, limits attachment.ImageLimits) ([]byte, string, error) {
			upload, valid := gitlab.ParseUpload(path, source)
			if !valid || source.Instance != host.Account.URL || host.Acquire == nil {
				return nil, "", attachment.ErrUnavailable
			}
			useCtx, credential, release, err := host.Acquire(ctx, 30*time.Second)
			if err != nil {
				return nil, "", err
			}
			data, mime, err := gitlab.DownloadUploadWithCredential(useCtx, host.Account.URL, credential, upload, host.Transport, limits)
			if checkErr := release(); checkErr != nil {
				err = checkErr
			}
			return data, mime, err
		},
	}
}

func attachmentAccount(state notification.State, source platform.SourceRef, host platforms.AttachmentAccountHost) (registry.Account, error) {
	if source.Provider != "gitlab" {
		return registry.Account{}, host.Identity
	}
	var id, generation, origin string
	var user int64
	switch s := platforms.NotificationNative(state).(type) {
	case gitlab.EventsState:
		if source.Channel != "events" || s.Retired || s.Status == "binding_changed" || s.Binding.Project != source.Project || (s.ProjectID != source.ProjectID && s.Binding.ProjectID != source.ProjectID) {
			return registry.Account{}, host.Identity
		}
		id, generation, origin, user = s.Binding.PlatformID, s.Binding.PlatformGeneration, s.Binding.URL, s.UserID
	case gitlab.TodosState:
		if source.Channel != "todos" || s.Retired || s.Status == "binding_changed" {
			return registry.Account{}, host.Identity
		}
		id, generation, origin, user = s.Binding.PlatformID, s.Binding.PlatformGeneration, s.Binding.URL, s.Binding.UserID
	default:
		return registry.Account{}, host.Identity
	}
	account, err := host.Lookup(id)
	if err != nil {
		return registry.Account{}, host.Identity
	}
	if origin != source.Instance || account.URL != origin || account.Generation != generation || account.UserID != user {
		return registry.Account{}, host.Conflict
	}
	return account, nil
}
