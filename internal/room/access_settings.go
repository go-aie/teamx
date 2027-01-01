package room

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	accessLocal = "local"
	accessLAN   = "lan"
	accessProxy = "proxy"
)

func configuredAccessMode(c startupConfig) string {
	if c.Server.AccessMode != "" {
		return c.Server.AccessMode
	}
	if c.Server.RemoteEnabled != nil {
		if *c.Server.RemoteEnabled {
			return accessProxy
		}
		return accessLocal
	}
	if c.Server.PublicBaseURL != "" {
		return accessProxy // Preserve existing HTTPS deployments.
	}
	return accessLocal
}

func remoteAccessEnabled(c startupConfig) bool {
	return configuredAccessMode(c) != accessLocal
}

func validateRemoteAccess(c startupConfig, login bool) error {
	mode := configuredAccessMode(c)
	if c.Deployment.Mode == "multi-user" && c.Deployment.Authentication.Provider == "local" && mode == accessLAN {
		return errors.New("local accounts require HTTPS proxy or loopback access")
	}
	if mode != accessLocal && mode != accessLAN && mode != accessProxy {
		return errors.New("server.access_mode must be local, lan or proxy")
	}
	if mode != accessProxy {
		if c.Server.PublicBaseURL != "" || len(c.Server.TrustedProxies) > 0 {
			return errors.New("an external HTTPS origin and trusted proxies require HTTPS proxy mode")
		}
		if mode == accessLocal {
			return nil
		}
	}
	if !login {
		return errors.New("remote access requires login verification")
	}
	if mode == accessLAN {
		return nil
	}
	u, err := url.Parse(c.Server.PublicBaseURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || strings.Contains(c.Server.PublicBaseURL, "#") {
		return errors.New("remote access requires one HTTPS root origin in server.public_base_url")
	}
	return nil
}

func validateAccessListen(c startupConfig, address string) error {
	host, _, err := net.SplitHostPort(address)
	ip := net.ParseIP(host)
	n, portErr := strconv.Atoi(portFromAddress(address))
	if err != nil || ip == nil || portErr != nil || n < 0 || n > 65535 {
		return errors.New("listen must use an IP and port")
	}
	if !ip.IsLoopback() && !remoteAccessEnabled(c) {
		return errors.New("non-loopback listen requires remote access and login verification")
	}
	if !ip.IsLoopback() && !ip.IsUnspecified() {
		return errors.New("remote listen must use 0.0.0.0 or :: so local Agent connections remain available")
	}
	if configuredAccessMode(c) == accessLAN && !ip.IsUnspecified() {
		return errors.New("LAN access requires an all-interface listener")
	}
	return validateRemoteAccess(c, c.Access.LoginEnabled == nil || *c.Access.LoginEnabled)
}

func portFromAddress(address string) string {
	_, port, _ := net.SplitHostPort(address)
	return port
}

// Only actual private addresses of this server are advertised and accepted as
// LAN Hosts. Never trust an arbitrary Host or a forwarded client address.
func localLANHosts() []string {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var hosts []string
	for _, address := range addresses {
		prefix, err := netip.ParsePrefix(address.String())
		if err != nil {
			continue
		}
		ip := prefix.Addr().Unmap()
		if ip.IsPrivate() && !slices.Contains(hosts, ip.String()) {
			hosts = append(hosts, ip.String())
		}
	}
	slices.Sort(hosts)
	return hosts
}

func (a *serverAccess) localOrigin(origin string) bool {
	if origin == a.internal {
		return true
	}
	u, err := url.Parse(a.internal)
	return err == nil && origin == "http://"+net.JoinHostPort("localhost", u.Port())
}

// Wildcard listener addresses are never advertised to local clients or Agents.
func internalAccessEndpoint(address string) string {
	host, port, _ := net.SplitHostPort(address)
	if ip := net.ParseIP(host); ip != nil && !ip.IsLoopback() {
		if ip.To4() == nil {
			host = "::1"
		} else {
			host = "127.0.0.1"
		}
	}
	return "http://" + net.JoinHostPort(host, port)
}

func (a *serverAccess) writeSession(w http.ResponseWriter) {
	a.writeSubjectSession(w, a.subject())
}
func (a *serverAccess) writeSubjectSession(w http.ResponseWriter, subject userSubject) {
	w.Header().Set("Content-Type", "application/json")
	space := a.space.SpaceID
	if a.authority().users != nil && space == "" {
		space = a.authority().defaultSpace(subject)
	}
	result := map[string]any{"operator": subject.UserID, "user_id": subject.UserID, "auth_version": subject.AuthVersion, "space_id": space, "installation_id": a.installationID, "login_enabled": !a.authority().disabled, "deployment_managed": a.authority().users != nil}
	if auth := a.authority(); auth.localAccounts() {
		if entry, ok := auth.users.user(subject.UserID); ok {
			result["local_account"] = entry.Identity.Subject
		}
	}
	_ = json.NewEncoder(w).Encode(result)
}

type accessSettingsView struct {
	Version         uint64              `json:"version"`
	LoginEnabled    bool                `json:"login_enabled"`
	RemoteEnabled   bool                `json:"remote_enabled"`
	PublicBaseURL   string              `json:"public_base_url"`
	RestartRequired bool                `json:"restart_required"`
	RestartCommand  string              `json:"restart_command,omitempty"`
	RemoteActive    bool                `json:"remote_active"`
	Writable        bool                `json:"writable"`
	LoginRequired   bool                `json:"login_required"`
	AccessMode      string              `json:"access_mode"`
	ActiveMode      string              `json:"active_mode"`
	Port            string              `json:"port"`
	LANHosts        []string            `json:"lan_hosts"`
	PasswordPolicy  adminPasswordPolicy `json:"password_policy"`
}

// Caller holds a.mu. Listener/origin changes are persisted for the next start;
// authentication changes take effect immediately and revoke browser sessions.
func (a *serverAccess) settingsView() accessSettingsView {
	restart := a.activeMode != configuredAccessMode(a.config) || a.public != a.config.Server.PublicBaseURL && (a.public != a.internal || a.config.Server.PublicBaseURL != "")
	restart = restart || !slices.Equal(a.activeProxies, a.config.Server.TrustedProxies)
	if a.config.Server.Listen != nil {
		restart = restart || a.activeListen != *a.config.Server.Listen
	}
	port := portFromAddress(a.activeListen)
	if a.config.Server.Listen != nil {
		port = portFromAddress(*a.config.Server.Listen)
	}
	var command string
	if restart && a.managed {
		switch runtime.GOOS {
		case "darwin":
			command = "teamx service restart"
		case "linux":
			command = "sudo teamx service restart"
		}
	}
	return accessSettingsView{Version: a.version, LoginEnabled: !a.disabled, RemoteEnabled: remoteAccessEnabled(a.config), PublicBaseURL: a.config.Server.PublicBaseURL,
		RestartRequired: restart, RestartCommand: command, RemoteActive: a.activeMode != accessLocal, Writable: a.document != nil, LoginRequired: a.managed,
		AccessMode: configuredAccessMode(a.config), ActiveMode: a.activeMode, Port: port, LANHosts: append([]string{}, a.lanHosts...), PasswordPolicy: accessPasswordPolicy}
}

type accessSettingsInput struct {
	Caller          Caller `json:"caller"`
	ExpectedVersion uint64 `json:"expected_version"`
	LoginEnabled    bool   `json:"login_enabled"`
	RemoteEnabled   bool   `json:"remote_enabled"`
	PublicBaseURL   string `json:"public_base_url"`
	Token           string `json:"token"`
	CurrentToken    string `json:"current_token"`
	AccessMode      string `json:"access_mode"`
	Port            string `json:"port"`
}

func (a *serverAccess) confirmToken(token string) bool {
	if a.disabled {
		return true
	}
	if a.now().Before(a.retryAfter) {
		return false
	}
	hash := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(hash[:], a.admin[:]) != 1 {
		a.failedLogin(a.now())
		return false
	}
	a.attempts = 0
	return true
}

// A candidate has no authority until the user confirms and saves it.
func writePasswordCandidate(w http.ResponseWriter, includePolicy bool) {
	token, err := randomAccessToken()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	result := map[string]any{"token": token}
	if includePolicy {
		// Local accounts cannot read the deployment's access settings.
		result["password_policy"] = accessPasswordPolicy
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (a *serverAccess) serveSettings(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/v1/access/settings" && r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(a.settingsView())
		return
	}
	if r.Method != http.MethodPost {
		accessError(w, 405, "method_not_allowed")
		return
	}
	if a.configFenced.Load() {
		writeAPIError(w, ErrClosing)
		return
	}
	var input accessSettingsInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		accessError(w, 400, "invalid_request")
		return
	}
	if input.Caller.Kind != "human" || input.Caller.ID != requestOperator(r) || input.Caller.MembershipID != "" {
		accessError(w, 403, "identity_mismatch")
		return
	}
	switch r.URL.Path {
	case "/v1/access/settings/generate":
		writePasswordCandidate(w, false)
		return
	case "/v1/access/settings":
	default:
		accessError(w, 404, "not_found")
		return
	}
	if !a.confirmToken(input.CurrentToken) {
		accessError(w, 403, "current_token_required")
		return
	}
	if input.ExpectedVersion != a.version {
		writeAPIError(w, ErrConflict)
		return
	}
	if a.document == nil {
		writeAPIError(w, ErrRequest)
		return
	}
	if a.executionRequiresAuth && !input.LoginEnabled {
		writeAPIError(w, invalidField("login_enabled", "隔离执行需要登录验证。"))
		return
	}
	if a.managed && !input.LoginEnabled {
		writeAPIError(w, invalidField("login_enabled", "后台服务需要登录验证。"))
		return
	}
	if !input.LoginEnabled && a.activeMode != accessLocal {
		writeAPIError(w, invalidField("login_enabled", "非本机入口仍在运行。请先切换为仅本机并重启，再关闭登录验证。"))
		return
	}
	next := a.config
	next.Access.SettingsVersion = a.version + 1
	next.Access.LoginEnabled = &input.LoginEnabled
	next.Server.RemoteEnabled = &input.RemoteEnabled
	next.Server.AccessMode = input.AccessMode
	next.Server.PublicBaseURL = strings.TrimSpace(input.PublicBaseURL)
	mode := configuredAccessMode(next)
	input.RemoteEnabled = mode != accessLocal
	if mode != accessProxy {
		next.Server.PublicBaseURL = ""
		next.Server.TrustedProxies = nil
	}
	if err := validateRemoteAccess(next, input.LoginEnabled); err != nil {
		writeAPIError(w, invalidField("access_mode", err.Error()))
		return
	}
	port := portFromAddress(a.activeListen)
	if a.config.Server.Listen != nil {
		port = portFromAddress(*a.config.Server.Listen)
	}
	if input.Port != "" {
		n, err := strconv.Atoi(input.Port)
		if err != nil || n < 1 || n > 65535 {
			writeAPIError(w, invalidField("port", "端口需为 1–65535。"))
			return
		}
		port = strconv.Itoa(n)
	}
	if input.Token != "" {
		if message := newAdminPasswordError(input.Token); message != "" {
			writeAPIError(w, invalidField("token", message))
			return
		}
	}
	token := input.Token
	if input.LoginEnabled && token == "" {
		var err error
		token, err = readAdminToken(adminTokenPath(a.config))
		if err != nil {
			writeAPIError(w, invalidField("token", "请先生成或输入访问密码。"))
			return
		}
	}
	if token != "" {
		id, err := newOpaqueID()
		if err != nil {
			writeAPIError(w, err)
			return
		}
		next.Access.AdminTokenFile = filepath.Join("auth", "admin-token-"+id)
		if err := makeDurableDir(filepath.Dir(adminTokenPath(next))); err != nil {
			writeAPIError(w, err)
			return
		}
		// Install an immutable credential first. The atomic config replacement
		// is the sole activation point; failures cannot destroy the old token.
		if err := installMissing(adminTokenPath(next), []byte(token+"\n")); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	doc := a.document
	doc.mu.Lock()
	err := doc.commitLocked(func(source []byte) ([]byte, func(), error) {
		if input.ExpectedVersion != a.version {
			return nil, nil, ErrConflict
		}
		var values map[string]any
		if err := toml.Unmarshal(source, &values); err != nil {
			return nil, nil, err
		}
		server, _ := values["server"].(map[string]any)
		if server == nil {
			server = map[string]any{}
		}
		next.Server.AccessMode = mode
		server["access_mode"], server["remote_enabled"], server["public_base_url"] = mode, input.RemoteEnabled, next.Server.PublicBaseURL
		if mode == accessProxy {
			if len(next.Server.TrustedProxies) == 0 {
				next.Server.TrustedProxies = []string{"127.0.0.1", "::1"}
			}
			server["trusted_proxies"] = next.Server.TrustedProxies
		} else {
			delete(server, "trusted_proxies")
		}
		// Preserve the port when switching between loopback and all interfaces.
		address, _ := server["listen"].(string)
		if address == "" {
			address = strings.TrimPrefix(a.internal, "http://")
		}
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return nil, nil, err
		}
		if mode != configuredAccessMode(a.config) {
			host = "127.0.0.1"
		}
		if mode == accessLAN {
			host = "0.0.0.0"
		}
		address = net.JoinHostPort(host, port)
		server["listen"] = address
		next.Server.Listen = &address
		section, err := toml.Marshal(struct {
			Server map[string]any `toml:"server"`
			Access accessConfig   `toml:"access"`
		}{server, next.Access})
		if err != nil {
			return nil, nil, err
		}
		base, err := removeConfigSubtrees(source, []string{"server"}, []string{"access"})
		if err != nil {
			return nil, nil, err
		}
		changed := a.disabled == input.LoginEnabled || token != "" && sha256.Sum256([]byte(token)) != a.admin
		sessions := maps.Clone(a.sessions)
		if changed {
			clear(sessions)
		}
		if cookie, err := r.Cookie(a.cookieName()); err == nil {
			delete(sessions, sha256.Sum256([]byte(cookie.Value)))
		}
		// Revoke durably before activating settings. A later config failure
		// can require re-login, but cannot resurrect an acknowledged logout.
		if !maps.Equal(sessions, a.sessions) {
			if err := a.replaceSessions(sessions); err != nil {
				return nil, nil, err
			}
		}
		return append(append(base, '\n'), section...), func() {
			a.config, a.disabled = next, !input.LoginEnabled
			if input.LoginEnabled {
				a.admin = sha256.Sum256([]byte(token))
			}
			if changed {
				clear(a.sessions)
			}
			a.version++
			a.revokeUIUpdatesLocked(true)
		}, nil
	})
	doc.mu.Unlock()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	http.SetCookie(w, a.cookie("", -1))
	_ = json.NewEncoder(w).Encode(a.settingsView())
}
