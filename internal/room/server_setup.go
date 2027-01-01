package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

func modelSetupRequired(config startupConfig) bool {
	if config.Models != nil {
		return !config.externalOnly() && len(config.Models.Entries) == 0
	}
	if requireFreshModelHome(config) == nil {
		return true
	}
	if config.Runtime == nil || validateTeamRuntime(*config.Runtime) != nil {
		return true
	}
	return strings.TrimSpace(legacyModelCredential(config.Runtime.Model.APIKeyEnv, config.Env)) == ""
}

var errModelSetupSaved = errors.New("model setup saved")

type setupModelInput struct {
	RuntimeEpoch    string `json:"runtime_epoch"`
	RequestID       string `json:"request_id"`
	ExpectedVersion uint64 `json:"expected_version"`
	ModelParameters
	APIKey string `json:"api_key,omitempty"`
}
type setupOperation struct {
	ID      string `json:"operation_id"`
	Digest  string `json:"-"`
	Status  string `json:"status"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Field   string `json:"field,omitempty"`
}

// Candidate keys are private immutable references, never API response fields.
type savedSetupOperation struct {
	Operation       setupOperation `json:"operation"`
	Digest          string         `json:"digest"`
	Entry           modelEntry     `json:"entry"`
	Credential      string         `json:"candidate_credential,omitempty"`
	ExpectedVersion uint64         `json:"expected_version"`
}

type firstModelSetup struct {
	openBuiltin                           func() (*modelService, error)
	external                              *configDocument
	version                               uint64
	externalSaved                         atomic.Bool // A later document write may reconcile an uncertain commit.
	spaceID, runtimeEpoch, resetRequestID string
	blocked                               error
	mu                                    sync.Mutex
	service                               *modelService
	routing                               *modelRoutingView
	prefill                               ModelParameters
	prefillKey                            string
	path                                  string
	operation                             *savedSetupOperation
	saved                                 chan struct{}
	ctx                                   context.Context
	workers                               sync.WaitGroup
}

// Personal first use with no model, source or previous attempt can defer
// launcher discovery and the entire credential store until a model submission.
func newFirstUse(ctx context.Context, config startupConfig, settings *systemSettings, access *serverAccess, probe builtinModelProbe, protected ...[]string) (*firstModelSetup, error) {
	path := filepath.Join(filepath.Dir(config.path), "model-setup.json")
	_, err := os.Lstat(path)
	if !personalCodex(access) || config.execution != nil || access.identity.Space.ModelSourceSpaceID != "" ||
		config.externalOnly() || config.hasBuiltinModel() || config.Runtime != nil && !reflect.DeepEqual(config.Runtime.Model, dsh.ModelConfig{}) ||
		!errors.Is(err, os.ErrNotExist) || checkFirstModelHome(config, protected...) != nil {
		return newFirstModelSetup(ctx, config, settings, probe, protected...)
	}
	f := &firstModelSetup{routing: modelRoutingOptions(config.routing), external: settings.configDocument, path: path, saved: make(chan struct{}, 1), ctx: ctx}
	if config.Models != nil {
		f.version = config.Models.Version
	}
	f.openBuiltin = func() (*modelService, error) {
		return openSetupModelService(config, settings, probe, protected...)
	}
	return f, nil
}

func (f *firstModelSetup) selectExternal(version uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.external == nil || f.version != version || f.blocked != nil {
		return ErrConflict
	}
	if f.externalSaved.Load() {
		return nil
	}
	if f.operation != nil && f.operation.Operation.Status != "failed" {
		return ErrBusy
	}
	doc := f.external
	doc.mu.Lock()
	defer doc.mu.Unlock()
	return doc.commitLocked(func(source []byte) ([]byte, func(), error) {
		if f.externalSaved.Load() {
			return nil, nil, nil
		}
		if f.service != nil && f.service.current.Version != version {
			return nil, nil, ErrConflict
		}
		catalog := modelCatalog{SchemaVersion: 1, Version: version + 1, ExternalOnly: true, Entries: []modelEntry{}}
		next, err := patchModelCatalog(source, catalog)
		return next, func() {
			f.externalSaved.Store(true)
			f.saved <- struct{}{}
		}, err
	})
}

func openSetupModelService(config startupConfig, settings *systemSettings, probe builtinModelProbe, protected ...[]string) (*modelService, error) {
	s, err := newModelService(config, settings, filepath.Dir(config.path), protected...)
	if err != nil {
		return nil, err
	}
	if s.launcher.BinaryPath == "" {
		s.launcher.BinaryPath, err = exec.LookPath("dsh")
		if err == nil {
			s.launcher.BinaryPath, _ = filepath.Abs(s.launcher.BinaryPath)
		}
	}
	if probe != nil {
		s.probe = probe
	} else if s.launcher.Execution == nil && checkManagedLauncher(dshProfile{BinaryPath: s.launcher.BinaryPath, BinaryArgs: s.launcher.BinaryArgs}) != nil {
		s.launcher.BinaryPath = ""
	}
	s.launcherConfigMissing = config.Runtime == nil || config.Runtime.DSH.BinaryPath == ""
	return s, nil
}

func newFirstModelSetup(ctx context.Context, config startupConfig, settings *systemSettings, probe builtinModelProbe, protected ...[]string) (*firstModelSetup, error) {
	if err := checkFirstModelHome(config, protected...); err != nil {
		prefill := ModelParameters{}
		if config.Runtime != nil {
			prefill = parametersFromLegacyModel(config.Runtime.Model)
		}
		return &firstModelSetup{routing: modelRoutingOptions(config.routing), blocked: err, prefill: prefill, saved: make(chan struct{}, 1)}, nil
	}
	var prefill ModelParameters
	var key string
	legacyEnv := ""
	if config.Runtime != nil {
		runtime := *config.Runtime
		prefill = parametersFromLegacyModel(runtime.Model)
		legacyEnv = runtime.Model.APIKeyEnv
		legacyCheck := launcherCheckModel()
		legacyCheck.APIKeyEnv = legacyEnv
		if dsh.CheckConfig(dsh.Options{BinaryPath: "/prefill-check", Model: legacyCheck}) == nil && !isRoomToolEnv(legacyEnv) && legacyEnv != "TEAMX_CLI" {
			key = legacyModelCredential(legacyEnv, config.Env)
		}
		runtime.Model = dsh.ModelConfig{}
		config.Runtime = &runtime
	}
	s, err := openSetupModelService(config, settings, probe, protected...)
	if err != nil {
		return nil, err
	}
	s.legacyKeyEnv = legacyEnv
	s.removeLegacyModel = config.Runtime != nil
	if config.Models != nil && len(config.Models.Entries) > 0 {
		entry, err := config.Models.resolve(modelSelection{Mode: "default"})
		if err != nil {
			return nil, err
		}
		prefill = entry.ModelParameters.clone()
		credential, err := s.credentials.get(entry.CredentialRef)
		if err == nil {
			key = credential.Value
		}
	}
	f := &firstModelSetup{routing: modelRoutingOptions(config.routing), service: s, prefill: prefill, prefillKey: key, path: filepath.Join(filepath.Dir(config.path), "model-setup.json"), saved: make(chan struct{}, 1), ctx: ctx}
	var op savedSetupOperation
	if err := readSnapshot(f.path, &op, maxPrivateFileBytes); err == nil {
		if !safeMembershipID(op.Operation.ID) || op.Digest == "" {
			return nil, ErrInvalid
		}
		op.Operation.Digest = op.Digest
		if op.Operation.Status == "validating" {
			if validCredentialRef(op.Credential) {
				_ = os.Remove(filepath.Join(s.credentials.dir, op.Credential))
			}
			op.Credential = ""
			op.Operation.Status, op.Operation.Code, op.Operation.Message = "failed", "interrupted", "验证被服务重启中断，请重新验证。"
			if err := f.persist(&op); err != nil {
				return nil, err
			}
		}
		f.operation = &op
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return f, nil
}

func (f *firstModelSetup) persist(op *savedSetupOperation) error {
	return (&snapshotWriter{ops: defaultSnapshotOps()}).save(f.path, op, maxPrivateFileBytes)
}
func (f *firstModelSetup) state(access *serverAccess) any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var operation *setupOperation
	if f.operation != nil {
		copy := f.operation.Operation
		operation = &copy
	}
	version := f.version
	if f.service != nil {
		version = f.service.snapshot().Version
	}
	return struct {
		SpaceID              string            `json:"space_id"`
		RuntimeEpoch         string            `json:"runtime_epoch"`
		ResetRequestID       string            `json:"reset_request_id"`
		ExternalAvailable    bool              `json:"external_available,omitempty"`
		Writable             bool              `json:"writable"`
		Message              string            `json:"message,omitempty"`
		SetupRequired        bool              `json:"setup_required"`
		Version              uint64            `json:"version"`
		Model                ModelParameters   `json:"model"`
		Defaults             *deploymentModel  `json:"model_defaults,omitempty"`
		Routing              *modelRoutingView `json:"model_routing,omitempty"`
		GatewayAvailable     bool              `json:"gateway_available,omitempty"`
		CredentialConfigured bool              `json:"credential_configured"`
		Operation            *setupOperation   `json:"operation,omitempty"`
	}{
		SpaceID: f.spaceID, RuntimeEpoch: f.runtimeEpoch, ResetRequestID: f.resetRequestID,
		ExternalAvailable: f.external != nil, Writable: f.blocked == nil, Message: setupBlockedMessage(f.blocked),
		SetupRequired: !f.externalSaved.Load(), Version: version, Model: f.prefill, Defaults: access.deploymentModel(), Routing: f.routing,
		GatewayAvailable:     access.gatewayAvailable() && f.needsGatewayLocked(access.authority().config.login.Gateway),
		CredentialConfigured: f.prefillKey != "", Operation: operation,
	}
}

func (f *firstModelSetup) submit(input setupModelInput) (setupOperation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.submitLocked(input)
}

func (f *firstModelSetup) submitLocked(input setupModelInput) (setupOperation, error) {
	if f.blocked != nil {
		return setupOperation{}, &requestDiagnostic{cause: ErrRequest, Message: setupBlockedMessage(f.blocked)}
	}
	if f.externalSaved.Load() {
		return setupOperation{}, ErrConflict
	}
	if !safeMembershipID(input.RequestID) {
		return setupOperation{}, ErrRequest
	}
	if input.Protocol == "" {
		input.Protocol = "openai-completions"
	}
	if input.APIKey == "" && f.prefillKey != "" {
		if input.Protocol != f.prefill.Protocol || strings.TrimSuffix(input.BaseURL, "/") != strings.TrimSuffix(f.prefill.BaseURL, "/") {
			return setupOperation{}, invalidField("api_key", "接口地址或协议已更改，请重新填写 API Key。")
		}
		input.APIKey = f.prefillKey
	}
	if strings.TrimSpace(input.APIKey) == "" {
		return setupOperation{}, invalidField("api_key", "请输入 API Key。")
	}
	if f.service == nil {
		service, err := f.openBuiltin()
		if err != nil {
			return setupOperation{}, err
		}
		f.service = service
	}
	if f.service.launcher.BinaryPath == "" {
		return setupOperation{}, &requestDiagnostic{cause: ErrRequest, Message: "部署机缺少 DSH，请从完整发行目录运行 ./start。"}
	}
	model := input.ModelParameters.materialize()
	if err := dsh.CheckConfig(dsh.Options{BinaryPath: f.service.launcher.BinaryPath, Model: model}); err != nil {
		return setupOperation{}, modelConfigDiagnostic(err)
	}
	data, _ := json.Marshal(input)
	digest := sha256.Sum256(data)
	fingerprint := hex.EncodeToString(digest[:])
	if f.operation != nil {
		if f.operation.Operation.ID == input.RequestID {
			if f.operation.Digest != fingerprint {
				return setupOperation{}, ErrConflict
			}
			return f.operation.Operation, nil
		}
		if f.operation.Operation.Status == "validating" || f.operation.Operation.Status == "saved" {
			return setupOperation{}, ErrBusy
		}
	}
	if f.service.snapshot().Version != input.ExpectedVersion {
		return setupOperation{}, ErrConflict
	}
	if err := dsh.CheckRouting(model, f.service.launcher.Routing); err != nil {
		return setupOperation{}, modelConfigDiagnostic(err)
	}
	ref, err := f.service.credentials.put(input.APIKey)
	if err != nil {
		return setupOperation{}, err
	}
	op := &savedSetupOperation{Operation: setupOperation{ID: input.RequestID, Digest: fingerprint, Status: "validating"}, Digest: fingerprint, Entry: modelEntry{ID: "daily", Name: input.ModelID, ModelParameters: input.ModelParameters.clone()}, Credential: ref, ExpectedVersion: input.ExpectedVersion}
	if err := f.persist(op); err != nil {
		_ = os.Remove(filepath.Join(f.service.credentials.dir, ref))
		return setupOperation{}, err
	}
	f.operation = op
	f.workers.Add(1)
	go f.validate(op)
	return op.Operation, nil
}
func (f *firstModelSetup) validate(op *savedSetupOperation) {
	defer f.workers.Done()
	ctx, cancel := context.WithTimeout(f.ctx, 90*time.Second)
	defer cancel()
	key, err := f.service.credentials.get(op.Credential)
	var catalog modelCatalog
	if err == nil {
		catalog, err = f.service.save(ctx, modelSave{Entry: op.Entry, APIKey: key.Value, OperationID: op.Operation.ID, ExpectedVersion: op.ExpectedVersion, MakeDefault: true})
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err != nil {
		op.Operation.Status, op.Operation.Code, op.Operation.Message = "failed", "validation_failed", "模型未保存，请检查设置后重新验证。"
		var diagnostic *dsh.ProbeError
		if errors.As(err, &diagnostic) {
			op.Operation.Code = diagnostic.Stage + ":" + diagnostic.Code
			op.Operation.Field, op.Operation.Message = setupProbeDiagnostic(diagnostic)
		}
		if errors.Is(err, ErrConflict) {
			op.Operation.Code, op.Operation.Message = "conflict", "配置已被其他程序修改，请重启服务后重试。"
		}
	} else {
		entry, resolveErr := catalog.resolve(modelSelection{Mode: "default"})
		if resolveErr != nil || !reflect.DeepEqual(entry.ModelParameters.materialize(), op.Entry.ModelParameters.materialize()) {
			err = ErrConflict
		}
		if err != nil {
			op.Operation.Status, op.Operation.Code, op.Operation.Message = "failed", "conflict", "已保存的配置与目标不一致，请重启核对。"
		}
		if err == nil {
			op.Operation.Status, op.Operation.Message = "saved", "模型已通过文本和工具验证并保存，正在初始化助理。"
		}
	}
	// Publish completion before transitioning listeners. A crash after catalog
	// commit is recovered from the catalog and normal default creation receipt.
	if persistErr := f.persist(op); persistErr != nil {
		op.Operation.Status, op.Operation.Code, op.Operation.Message = "failed", "storage", "保存结果需要核对，请重启服务；已验证的配置会继续初始化。"
		return
	}
	_ = os.Remove(filepath.Join(f.service.credentials.dir, op.Credential))
	op.Credential = ""
	if op.Operation.Status == "saved" {
		select {
		case f.saved <- struct{}{}:
		default:
		}
	}
}

// No Room manager, platform worker or real business tools exist in setup mode.
func serveSetupRequired(ctx context.Context, listener net.Listener, config startupConfig, settings *systemSettings, access *serverAccess, ready func(any) error, stderr io.Writer, probe builtinModelProbe) (runErr error) {
	dataDir := *config.Server.DataDir
	if err := makeDurableDir(dataDir); err != nil {
		return err
	}
	lock, err := lockDirectory(dataDir)
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, unlockDirectory(lock)) }()
	workerCtx, stop := context.WithCancel(ctx)
	defer stop()
	var protected [][]string
	if spaces := access.authority().spaces; spaces != nil && access.identity.Space.Reset != nil && !access.identity.Space.resetting() {
		paths, err := spaces.resetProtection(access.identity.Space, config.path)
		if err != nil {
			return err
		}
		protected = append(protected, paths)
	}
	setup, err := newFirstUse(workerCtx, config, settings, access, probe, protected...)
	if err != nil {
		return err
	}
	setup.spaceID, setup.runtimeEpoch, setup.resetRequestID = access.space.SpaceID, access.space.RuntimeEpoch, access.identity.Space.ResetID()
	defer func() { stop(); setup.workers.Wait() }()
	if setup.external == nil {
		setup.initializeModelDefaults(workerCtx, access)
	}
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10,
		Handler: access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/" && r.Method == "GET" {
				http.Redirect(w, r, "/access", http.StatusSeeOther)
				return
			}
			if r.URL.Path == "/v1/setup" && r.Method == "GET" {
				_ = writeJSON(w, setup.state(access))
				return
			}
			if r.URL.Path == "/v1/setup/gateway" && r.Method == http.MethodPost {
				var input struct {
					Caller       Caller `json:"caller"`
					RuntimeEpoch string `json:"runtime_epoch"`
				}
				if !decodeToolRequest(w, r, &input) {
					return
				}
				if input.RuntimeEpoch == "" || input.RuntimeEpoch != setup.runtimeEpoch {
					writeAPIError(w, ErrIdentity)
					return
				}
				if err := access.prepareGateway(r, setup); err != nil {
					if errors.Is(err, errGatewayBootstrap) {
						accessError(w, 503, "model_key_unavailable")
					} else {
						writeAPIError(w, err)
					}
					return
				}
				// The arrival notification may still be queued. Return the same
				// operation to all tabs even when validation has just started.
				parameters, key, _ := access.defaultModelSource()
				setup.submitDefaultModel(parameters, key)
				_ = writeJSON(w, setup.state(access))
				return
			}
			if r.URL.Path == "/v1/setup/external" && r.Method == "POST" {
				var input struct {
					Caller          Caller `json:"caller"`
					RuntimeEpoch    string `json:"runtime_epoch"`
					ExpectedVersion uint64 `json:"expected_version"`
				}
				if !decodeToolRequest(w, r, &input) {
					return
				}
				if input.RuntimeEpoch == "" || input.RuntimeEpoch != access.space.RuntimeEpoch {
					writeAPIError(w, ErrIdentity)
					return
				}
				if err := setup.selectExternal(input.ExpectedVersion); err != nil {
					writeAPIError(w, err)
					return
				}
				_ = writeJSON(w, map[string]string{"status": "saved"})
				return
			}
			if r.URL.Path == "/v1/setup/model" && r.Method == "POST" {
				var input setupModelInput
				dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
				dec.DisallowUnknownFields()
				if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
					accessError(w, 400, "invalid_request")
					return
				}
				if input.RuntimeEpoch == "" || input.RuntimeEpoch != access.space.RuntimeEpoch {
					writeAPIError(w, ErrIdentity)
					return
				}
				op, err := setup.submit(input)
				input.APIKey = ""
				if err != nil {
					writeAPIError(w, err)
					return
				}
				w.WriteHeader(http.StatusAccepted)
				_ = writeJSON(w, op)
				return
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = writeJSON(w, map[string]any{"status": "setup_required", "ready": false})
		}))}
	defer server.Close()
	done := make(chan error, 1)
	go func() { done <- serveRuntimeHTTP(server, listener) }()
	if err := ready(struct {
		Endpoint string `json:"endpoint"`
		Status   string `json:"status"`
		Ready    bool   `json:"ready"`
	}{internalAccessEndpoint(listener.Addr().String()), "setup_required", false}); err != nil {
		return err
	}
	if access != nil && access.disabled {
		fmt.Fprintf(stderr, "打开 %s/access 完成首次设置。当前仅本机访问，无需登录。\n", internalAccessEndpoint(listener.Addr().String()))
	} else {
		fmt.Fprintf(stderr, "打开 %s/access 登录并完成首次设置。管理 token 文件：%s\n", internalAccessEndpoint(listener.Addr().String()), adminTokenPath(access.config))
	}
	select {
	case <-ctx.Done():
	case <-setup.saved:
		err = errModelSetupSaved
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), serviceShutdownTimeout)
	defer cancel()
	return errors.Join(err, shutdownRuntimeHTTP(server, listener, shutdownCtx))
}

func setupBlockedMessage(err error) string {
	if err == nil {
		return ""
	}
	return "已有数据需要模型迁移，当前版本尚未开放此实例的模型写入；请在部署机修复原配置。"
}

// The first-use write route remains idempotent after the listener transitions
// into the manager. It can only return the original accepted result.
func (m *roomManager) serveCompletedModelSetup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if m.config.models == nil {
		writeAPIError(w, ErrRequest)
		return
	}
	var input setupModelInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		accessError(w, 400, "invalid_request")
		return
	}
	var op savedSetupOperation
	if readSnapshot(filepath.Join(filepath.Dir(m.settings.path), "model-setup.json"), &op, maxPrivateFileBytes) != nil || input.RequestID != op.Operation.ID {
		writeAPIError(w, ErrConflict)
		return
	}
	catalog := m.config.models.catalog()
	entry, err := catalog.resolve(modelSelection{Mode: "default"})
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if input.Protocol == "" {
		input.Protocol = "openai-completions"
	}
	credential, err := m.config.models.Credentials.get(entry.CredentialRef)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if !reflect.DeepEqual(input.ModelParameters.materialize(), entry.materialize()) || (input.APIKey != "" && input.APIKey != credential.Value) {
		writeAPIError(w, ErrConflict)
		return
	}
	if input.APIKey == "" {
		input.APIKey = credential.Value
	}
	data, _ := json.Marshal(input)
	input.APIKey = ""
	digest := sha256.Sum256(data)
	if hex.EncodeToString(digest[:]) != op.Digest || catalog.Version != op.ExpectedVersion+1 {
		writeAPIError(w, ErrConflict)
		return
	}
	op.Operation.Status = "saved"
	op.Operation.Message = "模型已验证保存；助理初始化状态请查看当前对话。"
	_ = writeJSON(w, op.Operation)
}
