package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/registry"
)

func referenceApplication() *platforms.ReferenceApplication {
	return &platforms.ReferenceApplication{IndependentOfTool: true, ProjectTarget: projectActionTarget, ProjectReceipt: projectActionReceipt, Access: referenceAccess, Bind: bindActions, Timeout: 150 * time.Second, PrepareInput: prepareInput,
		Followup: func(ctx context.Context, source platform.SourceRef, access platform.AccessContext, read platforms.AccountRead) (platform.TargetResolution, error) {
			return gitlab.ResolveTarget(ctx, platform.TargetLocator{Source: &source}, access, nativeRead(read))
		},
	}
}

func referenceAccess(a platform.AccessContext, account registry.Account, receiver platform.AccountIdentity) platform.AccessContext {
	a.Account = platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "gitlab", Instance: account.URL}, ID: platform.ExternalID{Namespace: "gitlab:rest:id", Value: strconv.FormatInt(account.UserID, 10)}}
	a.Receiver = platform.AccountIdentity{}
	if receiver.ID.Valid() {
		a.Receiver = platform.AccountIdentity{IdentityScope: a.Account.IdentityScope, ID: receiver.ID}
	}
	return a
}

func nativeRead(read platforms.AccountRead) gitlab.ReadAPI {
	return func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (gitlab.APIResponse, error) {
		r, e := read(ctx, path, q, h, limit)
		return gitlab.APIResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, e
	}
}

func prepareInput(raw string, decode func(json.RawMessage, any) error) (bool, error) {
	if raw == "" {
		return false, nil
	}
	if err := decode([]byte(raw), &gitlab.ImageActionInput{}); err != nil {
		return false, err
	}
	input, err := gitlab.DecodeImageActionInput([]byte(raw))
	return len(input.Images) > 0, gitlabImageInputDiagnostic(err)
}

func bindActions(host platforms.ReferenceHost) (platformtools.ActionSession, error) {
	if host.Input != "" {
		if err := host.ValidateInput([]byte(host.Input), &gitlab.ImageActionInput{}); err != nil {
			return platformtools.ActionSession{}, err
		}
	}
	callCtx, access, check, commitCheck, standalone, executionInput := host.Context, host.Access, host.Check, host.CommitCheck, host.Standalone, host.Input
	requestContext := func(ctx context.Context) (context.Context, func()) {
		// Parent directly to the admitted call so binding revocation propagates
		// synchronously. Preserve the capability's shorter overall deadline.
		var merged context.Context
		var cancel context.CancelFunc
		if deadline, ok := ctx.Deadline(); ok {
			merged, cancel = context.WithDeadline(callCtx, deadline)
		} else {
			merged, cancel = context.WithCancel(callCtx)
		}
		if final, ok := ctx.Value(platformtools.DispatchCheckKey{}).(platformtools.DispatchCheck); ok {
			merged = context.WithValue(merged, platformtools.DispatchCheckKey{}, final)
		}
		stop := context.AfterFunc(ctx, cancel)
		if ctx.Err() != nil {
			cancel()
		}
		return merged, func() { stop(); cancel() }
	}
	read := nativeRead(host.Read)
	guardedRead := func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (gitlab.APIResponse, error) {
		if err := check(ctx); err != nil {
			return gitlab.APIResponse{}, err
		}
		ctx, finish := requestContext(ctx)
		defer finish()
		response, err := read(ctx, path, q, h, limit)
		if currentErr := check(ctx); currentErr != nil {
			return gitlab.APIResponse{}, currentErr
		}
		return response, err
	}
	guardedWrite := func(ctx context.Context, objectType, project, iid, discussion, body string) (gitlab.APIResponse, error) {
		if check(ctx) != nil {
			return gitlab.APIResponse{}, gitlab.ErrNoteNotSent
		}
		ctx, finish := requestContext(ctx)
		defer finish()
		// Never discard a known write outcome after revocation. Further requests
		// still pass the guard; the original action retains the admitted account.
		useCtx, credential, release, err := host.Acquire(ctx, 30*time.Second)
		if err != nil {
			return gitlab.APIResponse{}, gitlab.ErrNoteNotSent
		}
		response, writeErr := gitlab.NewNoteAPIWithCredential(host.Account.URL, credential, host.Transport)(useCtx, objectType, project, iid, discussion, body)
		_ = release() // preserve the known write outcome even when authorization changed
		return response, writeErr
	}
	caps := platform.ReferenceCapabilities{Resolve: func(ctx context.Context, l platform.TargetLocator, a platform.AccessContext) (platform.TargetResolution, error) {
		if standalone {
			return gitlab.ResolveActionURL(ctx, l, a, guardedRead, host.Account.Username)
		}
		return gitlab.ResolveStoredActionTarget(ctx, l, a, guardedRead, host.Account.Username)
	}, CredentialKinds: []string{"gitlab:oauth"}}
	var lease platformtools.ImageLease
	var leaseMu sync.Mutex
	var selected gitlab.ImageActionInput
	closeSession := func() {
		leaseMu.Lock()
		if lease != nil {
			lease.Close()
		}
		leaseMu.Unlock()
		host.Close()
	}
	source := func(ctx context.Context, input gitlab.ImageActionInput) (gitlab.PreparedImageComment, error) {
		ctx, finish := requestContext(ctx)
		defer finish()
		leaseMu.Lock()
		defer leaseMu.Unlock()
		if lease == nil {
			refs := make([]platformtools.ImageRef, len(input.Images))
			for i, ref := range input.Images {
				refs[i] = platformtools.ImageRef{MessageSeq: ref.MessageSeq, AttachmentID: ref.AttachmentID}
			}
			var err error
			lease, err = host.Images(ctx, refs, check)
			if err != nil {
				return gitlab.PreparedImageComment{}, err
			}
			selected = input
		} else if !reflect.DeepEqual(selected, input) {
			return gitlab.PreparedImageComment{}, host.Conflict
		}
		if err := lease.Check(ctx); err != nil {
			return gitlab.PreparedImageComment{}, err
		}
		message := gitlab.PreparedImageComment{Body: input.Body}
		for _, img := range lease.Bytes() {
			message.Images = append(message.Images, gitlab.ActionImage{Data: img.Data, MIME: img.MIME, SHA256: img.SHA256})
		}
		return message, nil
	}
	checkImages := func(ctx context.Context) error {
		if err := check(ctx); err != nil {
			return err
		}
		leaseMu.Lock()
		defer leaseMu.Unlock()
		if lease != nil {
			return lease.Check(ctx)
		}
		return nil
	}
	upload := func(ctx context.Context, project string, index int, image gitlab.ActionImage, path string) (string, error) {
		ctx, finish := requestContext(ctx)
		defer finish()
		if err := checkImages(ctx); err != nil {
			return "", err
		}
		useCtx, credential, release, err := host.Acquire(ctx, 30*time.Second)
		if err != nil {
			return "", err
		}
		defer release()
		if err := checkImages(useCtx); err != nil {
			return "", err
		}
		return gitlab.NewImageUploadAPIWithCredential(host.Account.URL, credential, host.Transport)(useCtx, project, index, image, path)
	}
	write := func(ctx context.Context, q platform.TargetActionRequest, digest, body string) (gitlab.APIResponse, error) {
		ctx, finish := requestContext(ctx)
		defer finish()
		useCtx, credential, release, err := host.Acquire(ctx, 30*time.Second)
		if err != nil {
			return gitlab.APIResponse{}, gitlab.ErrNoteNotSent
		}
		defer release()
		final, ok := ctx.Value(platformtools.DispatchCheckKey{}).(platformtools.DispatchCheck)
		if !ok || checkImages(useCtx) != nil || final(useCtx, q, digest) != nil {
			return gitlab.APIResponse{}, gitlab.ErrNoteNotSent
		}
		// q.Input stays frozen; only the native body argument contains Markdown.
		return gitlab.NewImageNoteAPIWithCredential(host.Account.URL, credential, host.Transport)(useCtx, q.Target.Object.Type, q.Target.Containers[0].ID.Value, gitlabActionIID(q), q.Target.Discussion.Value, body)
	}
	var err error
	caps.Actions, err = gitlab.ImageReferenceActions(guardedRead, guardedWrite, write, upload, source, checkImages, host.Account.Username, executionInput)
	if err != nil {
		closeSession()
		return platformtools.ActionSession{}, gitlabImageInputDiagnostic(err)
	}
	// Keep one absolute session deadline through Inspect, Execute and OAuth calls.
	for op, cap := range caps.Actions {
		inspect, execute := cap.Inspect, cap.Execute
		cap.Inspect = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionInspection, error) {
			ctx, finish := requestContext(ctx)
			defer finish()
			r, err := inspect(ctx, q, a)
			return r, gitlabImageInputDiagnostic(err)
		}
		cap.Execute = func(ctx context.Context, q platform.TargetActionRequest, a platform.AccessContext) (platform.TargetActionResult, error) {
			ctx, finish := requestContext(ctx)
			defer finish()
			return execute(ctx, q, a)
		}
		caps.Actions[op] = cap
	}
	return platformtools.ActionSession{Access: access, Capabilities: caps, Check: check, CommitCheck: commitCheck, Close: closeSession}, nil
}

func gitlabImageInputDiagnostic(err error) error {
	var input *gitlab.ImageInputError
	if errors.As(err, &input) {
		return &platformtools.Diagnostic{Field: input.Field, Message: input.Expect}
	}
	return err
}

func gitlabActionIID(q platform.TargetActionRequest) string {
	for _, alias := range q.Aliases {
		if alias.Object.ID.Namespace == "gitlab:rest:iid" {
			return alias.Object.ID.Value
		}
	}
	return ""
}
