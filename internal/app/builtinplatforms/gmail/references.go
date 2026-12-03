package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/platform/account"
)

func referenceCapabilities() *platform.ReferenceCapabilities {
	return &platform.ReferenceCapabilities{CredentialKinds: []string{"oauth"}, Resolve: func(context.Context, platform.TargetLocator, platform.AccessContext) (platform.TargetResolution, error) {
		return platform.TargetResolution{}, platform.ErrCredential
	}, Read: func(context.Context, platform.ReadTargetRequest, platform.AccessContext) (platform.TargetPage, error) {
		return platform.TargetPage{}, platform.ErrCredential
	}}
}
func referenceAccess(a platform.AccessContext, _ registry.Account, _ platform.AccountIdentity) platform.AccessContext {
	a.Receiver = platform.AccountIdentity{}
	return a
}
func bindReferences(h account.ReferenceHost) (platform.ReferenceCapabilities, error) {
	caps := *referenceCapabilities()
	use := func(ctx context.Context, fn func(context.Context, platform.AccessCredential) error) error {
		if e := h.Check(ctx); e != nil {
			return e
		}
		call, cancel := context.WithCancel(h.Context)
		defer cancel()
		stop := context.AfterFunc(ctx, cancel)
		defer stop()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		use, c, done, e := h.Acquire(call, 30*time.Second)
		if e != nil {
			return e
		}
		e = fn(use, c)
		settled := done()
		if settled != nil {
			return settled
		}
		if check := h.Check(ctx); check != nil {
			return check
		}
		return diagnostic(e)
	}
	caps.Resolve = func(ctx context.Context, l platform.TargetLocator, a platform.AccessContext) (platform.TargetResolution, error) {
		var result platform.TargetResolution
		if a != h.Access {
			return result, platform.ErrReference
		}
		e := use(ctx, func(ctx context.Context, c platform.AccessCredential) (err error) {
			result, err = native.Resolve(ctx, h.Transport, h.Account, c, l)
			return err
		})
		if e != nil {
			return platform.TargetResolution{}, e
		}
		return result, nil
	}
	r := native.NewReader()
	caps.Read = func(ctx context.Context, q platform.ReadTargetRequest, a platform.AccessContext) (platform.TargetPage, error) {
		var result platform.TargetPage
		if a != h.Access {
			return result, platform.ErrReference
		}
		e := use(ctx, func(ctx context.Context, c platform.AccessCredential) (err error) {
			result, err = r.ReadTarget(ctx, h.Transport, h.Account, c, q, a)
			return err
		})
		if e != nil {
			return platform.TargetPage{}, e
		}
		return result, nil
	}
	return caps, nil
}
func publicReferences() *account.References {
	return &account.References{Capabilities: *referenceCapabilities(), Timeout: 30 * time.Second, Access: referenceAccess, Bind: bindReferences}
}
func referenceApplication() *platforms.ReferenceApplication {
	return &platforms.ReferenceApplication{LocalFollowup: true,
		Followup: func(ctx context.Context, s platform.SourceRef, _ platform.AccessContext, _ platforms.AccountRead) (platform.TargetResolution, error) {
			if e := ctx.Err(); e != nil {
				return platform.TargetResolution{}, e
			}
			return native.ResolveNotification(s, time.Now().UTC())
		},
		Access: referenceAccess, Timeout: 30 * time.Second, Bind: func(h platforms.ReferenceHost) (platformtools.ActionSession, error) {
			caps, e := bindReferences(account.ReferenceHost{Context: h.Context, Account: h.Account, Access: h.Access, Check: h.Check, Acquire: h.Acquire, Transport: h.Transport})
			return platformtools.ActionSession{Access: h.Access, Capabilities: caps, Check: h.Check, CommitCheck: h.CommitCheck, Close: h.Close}, e
		}}
}
func targetReader(r *native.Reader) func(context.Context, registry.Account, platform.AccessCredential, http.RoundTripper, platform.ReadTargetRequest, platform.AccessContext) (json.RawMessage, error) {
	return func(ctx context.Context, a registry.Account, c platform.AccessCredential, t http.RoundTripper, q platform.ReadTargetRequest, access platform.AccessContext) (json.RawMessage, error) {
		p, e := r.ReadTarget(ctx, t, a, c, q, access)
		if e != nil {
			return nil, diagnostic(e)
		}
		page := platformtools.TargetPage{Status: p.Status, ReasonCode: p.ReasonCode, Contents: p.Contents, Complete: p.Complete}
		if p.Next != nil {
			b, _ := json.Marshal(p.Next)
			page.Next = base64.RawURLEncoding.EncodeToString(b)
		}
		return json.Marshal(page)
	}
}
