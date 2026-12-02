//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/attachment"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func selectAttachmentApplication(t *testing.T, m *roomManager, svc *service, provider string, change func(*platforms.Definition)) {
	t.Helper()
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == provider {
			change(&d)
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	c, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog, svc.store.catalog = c, c
}

func TestSelectedAttachmentsServePreviewAndAgentMaterials(t *testing.T) {
	for _, provider := range []string{"lark", "gitlab"} {
		t.Run(provider, func(t *testing.T) {
			var m *roomManager
			var svc *service
			var id MemberIdentity
			var query url.Values
			var data []byte
			if provider == "lark" {
				h, member, q, image := larkImageHarness(t, false)
				m, svc, id, query, data = h.m, h.svc, member, q, image
			} else {
				h, service, member, q, image := attachmentFixture(t)
				m, svc, id, query, data = h.m, service, member, q, image
				m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
				})
			}
			m.bindPlatformReferences(svc)
			discoveries, matches, accounts, downloads := 0, 0, 0, 0
			selectAttachmentApplication(t, m, svc, provider, func(d *platforms.Definition) {
				app := *d.Attachments
				d.Attachments.Discover = func(saved string, source platform.SourceRef) platforms.ImageReferences {
					discoveries++
					return app.Discover(saved, source)
				}
				d.Attachments.Match = func(saved string, source platform.SourceRef, path string, model bool) bool {
					matches++
					return app.Match(saved, source, path, model)
				}
				d.Attachments.Account = func(state notification.State, source platform.SourceRef, host platforms.AttachmentAccountHost) (registry.Account, error) {
					accounts++
					return app.Account(state, source, host)
				}
				d.Attachments.Download = func(ctx context.Context, host platforms.AttachmentHost, source platform.SourceRef, path string, limits attachment.ImageLimits) ([]byte, string, error) {
					downloads++
					if host.Account.PlatformID == "" || host.Runtime.Native != m.connectionProviders[provider].Runtime.Native {
						t.Error("lost exact account or selected runtime")
					}
					m.mu.Lock()
					active := m.platformCalls.Len()
					m.mu.Unlock()
					if active == 0 {
						t.Error("download has no lifecycle Call")
					}
					return app.Download(ctx, host, source, path, limits)
				}
			})
			// The old temporary factory alias cannot participate in downloading.
			m.larkClients = nil
			if w := attachmentHTTP(m, query); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
				t.Fatal("selected preview download failed", w.Code, w.Body.String())
			}
			roomEnd := uint64(0)
			if provider == "gitlab" {
				roomEnd = 1
			}
			saveMaterialTurn(t, svc, id, roomEnd, 1)
			materials, err := svc.prepareDSHMaterials(t.Context(), materialInput(id, roomEnd, 1), 1, true)
			if err != nil || materialImageCount(materials.blocks("base")) == 0 {
				t.Fatal("selected Agent materials failed", err)
			}
			if discoveries == 0 || matches < 2 || accounts < 4 || downloads < 2 {
				t.Fatal("selected attachment callback bypassed", discoveries, matches, accounts, downloads)
			}
			selectAttachmentApplication(t, m, svc, provider, func(d *platforms.Definition) { d.Attachments = nil })
			if err := materials.check(t.Context()); err == nil {
				t.Fatal("prepared material survived missing attachment capability")
			}
			previous := downloads
			if w := attachmentHTTP(m, query); w.Code == 200 || downloads != previous {
				t.Fatal("missing capability fell back to native downloader")
			}
		})
	}
}

func TestSelectedAttachmentFailureSettlesCall(t *testing.T) {
	h, svc, _, query, _ := attachmentFixture(t)
	sentinel := errors.New("selected download unavailable")
	selectAttachmentApplication(t, h.m, svc, "gitlab", func(d *platforms.Definition) {
		d.Attachments.Download = func(context.Context, platforms.AttachmentHost, platform.SourceRef, string, attachment.ImageLimits) ([]byte, string, error) {
			return nil, "", sentinel
		}
	})
	_, _, _, err := h.m.downloadAttachment(t.Context(), attachmentRequest{ServiceInfo: svc.info, Seq: 1, Path: query.Get("path")}, nil, attachment.ImageLimits{})
	if !errors.Is(err, sentinel) {
		t.Fatal("selected failure was bypassed", err)
	}
	h.m.mu.Lock()
	active := h.m.platformCalls.Len()
	h.m.mu.Unlock()
	if active != 0 {
		t.Fatal("failed download leaked lifecycle Call", active)
	}
}
