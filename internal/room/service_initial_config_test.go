//go:build darwin || linux

package room

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/authn"
)

const hostedServiceSeed = `[server]
listen = "127.0.0.1:18088"
access_mode = "proxy"
public_base_url = "https://assistant.example.com"
trusted_proxies = ["127.0.0.1"]
[deployment]
mode = "multi-user"
[deployment.authentication]
provider = "opencsg"
issuer = "https://iam.example"
client_id = "teamx-client"
allowed_subjects = ["server-proven-subject"]
`

func TestServiceInitialConfigLocalAccounts(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	base, _, _ := strings.Cut(hostedServiceSeed, "provider =")
	seed := base + "provider = 'local'\n"
	for _, extra := range []string{"allow_all_authenticated=true", "allowed_subjects=['alice']", "hub_origin='https://hub.example'", "issuer='https://iam.example'", "client_id='client'", "client_secret_file='/private/secret'", "session_max_age='0s'"} {
		serviceTestFile(t, path, seed+extra, 0600)
		if _, err := readServiceInitialConfig(path); err == nil {
			t.Fatal("local configuration accepted", extra)
		}
	}
	serviceTestFile(t, path, seed, 0600)
	if _, err := readServiceInitialConfig(path); err != nil {
		t.Fatal(err)
	}
	var out, info bytes.Buffer
	if err := testApplication().writeServiceInstallResult(serviceRegistration{Home: home, Platform: "linux", Root: "/custom root", User: "teamx"}, map[string]any{}, &out, &info); err != nil || !strings.Contains(info.String(), "access users create") || !strings.Contains(info.String(), "sudo -u 'teamx' '/custom root/current/bin/teamx' access web-admin init") || strings.Contains(info.String(), "--config") || strings.Contains(info.String(), "admin-token") {
		t.Fatal("missing local account guidance", err)
	}
}

func TestServiceInitialConfigAllowsExplicitOpenAuthentication(t *testing.T) {
	p := filepath.Join(t.TempDir(), "open.toml")
	serviceTestFile(t, p, strings.Replace(hostedServiceSeed, `allowed_subjects = ["server-proven-subject"]`, `allow_all_authenticated = true`, 1), 0600)
	if _, err := readServiceInitialConfig(p); err != nil {
		t.Fatal("explicit open admission was rejected", err)
	}
}

func TestServiceInitialConfigAcceptsDirectOpenCSGWithoutEmbeddingSecret(t *testing.T) {
	home := t.TempDir()
	secret := filepath.Join(home, "client-secret")
	serviceTestFile(t, secret, "private-client-secret", 0600)
	seed := strings.Replace(hostedServiceSeed, `provider = "opencsg"`, `provider = "opencsg"`+"\nclient_secret_file = '"+filepath.ToSlash(secret)+"'", 1)
	path := filepath.Join(home, "seed.toml")
	serviceTestFile(t, path, seed, 0600)
	app := testApplication()
	app.Deployment.Gateway = deployment.Gateway{}
	document, err := app.readServiceInitialConfig(path)
	if err != nil {
		t.Fatal("OpenCSG installation seed rejected", err)
	}
	r := serviceRegistration{Root: t.TempDir(), Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid(), Execution: "srt"}
	if err := initializeServiceConfig(r, "/published/release", document); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
	if err != nil || strings.Contains(string(data), "private-client-secret") {
		t.Fatal("installation copied raw client credentials into TOML", err)
	}
	c, err := app.readDeployment(filepath.Join(r.Home, "config.toml"), true, true)
	if err != nil || c.Deployment.Authentication.Provider != "opencsg" || c.Deployment.Authentication.ClientSecretFile != secret {
		t.Fatal("installation did not preserve OpenCSG settings", err)
	}
	var factories spaceFactories
	if err := c.bindLogin(&factories); err != nil {
		t.Fatal(err)
	}
	if _, ok := factories.provider.(authn.RenewableProvider); !ok || factories.gateway != nil {
		t.Fatal("direct login requires session renewal without a Hub client")
	}
}

func TestDeploymentLoginRequiresExplicitImplementations(t *testing.T) {
	empty := Application{}
	noGateway := testApplication()
	noGateway.Deployment.Gateway = deployment.Gateway{}
	wrongSource := testApplication()
	wrongSource.Deployment.Gateway.Provider = "unrelated"
	local, _, _ := strings.Cut(hostedServiceSeed, "provider =")
	for _, tc := range []struct {
		name        string
		app         Application
		seed, field string
	}{
		{"local", empty, local + "provider='local'\n", "authentication.provider"},
		{"external", empty, hostedServiceSeed, "authentication.provider"},
		{"profile local", empty, managedProfile + localLoginInstance, "profile.instances (login).plugin"},
		{"profile external", empty, managedProfile + externalLoginInstance + "allow_all_authenticated=true\n", "profile.instances (login).plugin"},
		{"profile gateway", noGateway, managedProfile + externalLoginInstance + "allow_all_authenticated=true\n" + gatewayInstance, "profile.instances (gateway).config.hub_origin"},
		{"gateway", noGateway, hostedServiceSeed + "hub_origin='https://hub.example'\n", "authentication.hub_origin"},
		{"source", wrongSource, hostedServiceSeed + "hub_origin='https://hub.example'\n", "authentication.hub_origin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, "config.toml")
			serviceTestFile(t, path, tc.seed, 0600)
			action := "__check-deployment"
			if strings.Contains(tc.seed, "[profile]") {
				action = "__check-profile"
			}
			for _, args := range [][]string{
				{"service", action, path, "srt"},
				{"service", "install", "--archive", "unused.tar.gz", "--deployment-config", path},
				{"access", "init", "--config", path},
				{"serve", "--home", home},
			} {
				err := tc.app.Run(args, io.Discard, io.Discard)
				if err == nil || !strings.Contains(err.Error(), tc.field) || strings.Contains(err.Error(), "server-proven-subject") {
					t.Fatalf("%s: %v", args[0], err)
				}
			}
			for _, file := range []string{"auth", "users.json", "spaces.json", "multi-user-registration.json"} {
				if _, err := os.Lstat(filepath.Join(home, file)); !os.IsNotExist(err) {
					t.Fatalf("missing capability reached %s", file)
				}
			}
		})
	}
}

func TestDeploymentLoginResolvesWithoutReadingSecret(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	seed := strings.Replace(hostedServiceSeed, "https://iam.example", "https://iam.example///", 1) + "client_secret_file='" + filepath.Join(home, "not-created") + "'\n"
	serviceTestFile(t, path, seed, 0600)
	app := testApplication()
	app.Deployment.Gateway = deployment.Gateway{}
	c, err := app.readDeployment(path, true, false)
	if err != nil || c.login.Authority != "https://iam.example" || c.Deployment.Authentication.Issuer != "https://iam.example///" {
		t.Fatal("static selection altered session binding or required private credentials", err)
	}
	if _, err := app.readServiceInitialConfig(path); err == nil || !strings.Contains(err.Error(), "client_secret_file") || strings.Contains(err.Error(), "not-created") {
		t.Fatal("installer must validate the private file without disclosing it", err)
	}
}

func TestServiceHostedRecoveryChecksOnlyStagedData(t *testing.T) {
	r := serviceRegistration{Home: t.TempDir(), UID: os.Getuid()}
	stage := t.TempDir()
	serviceTestFile(t, filepath.Join(stage, "config.toml"), strings.Replace(hostedServiceSeed, "[server]", "[server]\ndata_dir='"+filepath.Join(r.Home, "data")+"'", 1), 0600)
	app := testApplication()
	serviceTestFile(t, filepath.Join(r.Home, "data", "live"), "live", 0600)
	if err := app.checkServiceDeployment(r, stage); err != nil {
		t.Fatal("preflight consulted live data", err)
	}
	serviceTestFile(t, filepath.Join(stage, "data", "old"), "old", 0600)
	if err := app.checkServiceDeployment(r, stage); err == nil || !strings.Contains(err.Error(), "existing business data") {
		t.Fatal("preflight ignored staged data", err)
	}
}

func TestServiceRegistrationIsReadableByOrdinaryCore(t *testing.T) {
	r := serviceRegistration{Root: t.TempDir(), Home: t.TempDir(), Execution: "srt", UID: os.Getuid()}
	if err := writeServiceRegistration(r); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(filepath.Join(r.Root, "service.json"))
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("ordinary service account cannot read deployment selection", info, err)
	}
}

func TestServiceHostedBootstrapPreparesProtectedDataBeforeAnyUser(t *testing.T) {
	root := bundleTestRoot(t)
	home := t.TempDir()
	r := serviceRegistration{Root: root, Home: home, UID: os.Getuid(), GID: os.Getgid(), Execution: "srt"}
	seedPath := filepath.Join(t.TempDir(), "initial.toml")
	serviceTestFile(t, seedPath, hostedServiceSeed, 0600)
	seed, err := readServiceInitialConfig(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := initializeServiceConfig(r, root, seed); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	for range 2 {
		if err := runBundle("init", []string{"--bundle-root", root, "--home", home}, &output, &output); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(filepath.Join(home, "data"))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			t.Fatal("SRT protected data directory was not initialized privately", info, err)
		}
	}
	for _, name := range []string{"first-access.json", "personal-space-registration.json", "users.json", "spaces.json"} {
		if _, err := os.Lstat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Fatal("bootstrap created a business identity", name, err)
		}
	}
}

func TestServiceInitialConfigSelectsCompositionBeforeIdentityReservation(t *testing.T) {
	r := serviceRegistration{Platform: "linux", Root: t.TempDir(), Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	r.Execution = "srt"
	input := filepath.Join(t.TempDir(), "initial.toml")
	serviceTestFile(t, input, hostedServiceSeed+`[deployment.network]
policy = "allowlist"
allowed_domains = ["docs.example"]
[deployment.model]
base_url = "https://models.example/v1"
model_id = "example"
api_key_url = "https://console.example/keys"
`, 0600)
	seed, err := readServiceInitialConfig(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := initializeServiceConfig(r, "/published/release", seed); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(r.Home, "config.toml")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := decodeStartupConfig(path, before)
	if err != nil {
		t.Fatal(err)
	}
	if c.Deployment.Mode != "multi-user" || c.Runtime == nil || c.Runtime.DSH.BinaryPath != filepath.Join(r.Root, "current/bin/dsh") || c.Access.LoginEnabled == nil || !*c.Access.LoginEnabled || c.Server.PublicBaseURL != "https://assistant.example.com" {
		t.Fatal("composition did not preserve managed runtime and authentication")
	}
	loaded, err := loadStartupConfig(path, true)
	if err != nil || loaded.Deployment.Network == nil || loaded.Deployment.Network.Policy != "allowlist" ||
		len(loaded.Deployment.Network.AllowedDomains) != 1 || loaded.Deployment.Network.AllowedDomains[0] != "docs.example" {
		t.Fatal("installation lost deployment network settings", err)
	}
	if loaded.Deployment.Model == nil || *loaded.Deployment.Model != (deploymentModel{BaseURL: "https://models.example/v1", ModelID: "example", APIKeyURL: "https://console.example/keys"}) {
		t.Fatal("installation lost model settings")
	}
	if loaded.Deployment.ConversationSharing != "authenticated" {
		t.Fatal("new multi-user installation did not enable login-only sharing")
	}
	if err := initializeServiceConfig(r, "/published/release", seed); err != nil {
		t.Fatal("interrupted installation could not resume", err)
	}
	seed.document["deployment"].(map[string]any)["mode"] = "personal"
	if err := initializeServiceConfig(r, "/published/release", seed); err == nil {
		t.Fatal("existing composition rebound")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("reinstall changed existing settings")
	}
	if _, err := os.Stat(filepath.Join(r.Home, "first-access.json")); !os.IsNotExist(err) {
		t.Fatal("seed reserved a personal identity", err)
	}
	initialized, err := testApplication().readDeployment(path, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := prepareFirstAccess(initialized); err != nil {
		t.Fatal("managed account initialization failed", err)
	}
	if _, err := os.Stat(filepath.Join(r.Home, "first-access.json")); !os.IsNotExist(err) {
		t.Fatal("first init published a personal reservation", err)
	}
	if _, err := readAdminToken(adminTokenPath(initialized)); err != nil {
		t.Fatal("deployment admin credential missing", err)
	}
}

func TestServiceInitialConfigRejectsHostOverridesAndDamagedHomes(t *testing.T) {
	for name, data := range map[string]string{
		"profile-execution": personalProfile + "[profile.execution]\nkind='native'\n",
		"missing-users":     "[profile]\nversion=1\n",
		"mixed":             personalProfile + "[deployment]\n",
		"retired-provider":  strings.Replace(hostedServiceSeed, `provider = "opencsg"`, `provider = "casdoor"`, 1),
		"broker-config":     strings.Replace(hostedServiceSeed, "issuer = \"https://iam.example\"\nclient_id = \"teamx-client\"\n", "", 1),
		"broker-origin":     hostedServiceSeed + "login_origin = 'https://opencsg.com'\n",
		"runtime":           hostedServiceSeed + "[runtime.dsh]\nbinary_path='/arbitrary'\n",
		"environment":       hostedServiceSeed + "[env]\nKEY='private'\n",
		"roots":             "[server]\ndata_dir='/other'\n[deployment]\nmode='personal'\n",
		"execution":         hostedServiceSeed + "[deployment.execution]\nkind='native'\n",
		"missing-mode":      "[server]\nlisten='127.0.0.1:8088'\n",
		"public-listen":     "[server]\nlisten='0.0.0.0:8088'\n[deployment]\nmode='personal'\n",
		"missing-admission": "[deployment]\nmode='multi-user'\n[deployment.authentication]\nprovider='opencsg'\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "seed.toml")
			serviceTestFile(t, path, data, 0600)
			if _, err := readServiceInitialConfig(path); err == nil {
				t.Fatal("unsupported seed accepted")
			}
		})
	}
	r := serviceRegistration{Root: t.TempDir(), Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid()}
	path := filepath.Join(t.TempDir(), "seed.toml")
	serviceTestFile(t, path, hostedServiceSeed, 0600)
	seed, err := readServiceInitialConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := initializeServiceConfig(r, "/release", seed); err == nil {
		t.Fatal("multi-user seed accepted native execution")
	}
	r.Execution = "srt"
	serviceTestFile(t, filepath.Join(r.Home, "users.json"), `{}`, 0600)
	if err := initializeServiceConfig(r, "/release", seed); err == nil {
		t.Fatal("missing configuration treated as fresh install")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readServiceInitialConfig(path); err == nil {
		t.Fatal("public seed accepted")
	}
}

func TestDeploymentNetworkValidation(t *testing.T) {
	for _, src := range []string{
		"[deployment]\nmode='personal'\n[deployment.network]\npolicy='public'\n",
		hostedServiceSeed + "[deployment.network]\npolicy='allowlist'\nallowed_domains=['*']\n",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		serviceTestFile(t, path, src, 0600)
		if _, err := readServiceInitialConfig(path); err == nil || !strings.Contains(err.Error(), "deployment.network") {
			t.Fatal("invalid installation seed", err)
		}
		if _, err := loadStartupConfig(path, true); err == nil || !strings.Contains(err.Error(), "deployment.network") {
			t.Fatal("invalid deployment config", err)
		}
	}
}

func TestDeploymentModelValidation(t *testing.T) {
	for _, src := range []string{
		"[deployment]\nmode='personal'\n[deployment.model]\nmodel_id='example'",
		hostedServiceSeed + "[deployment.model]\nbase_url='https://name:password@models.example/v1'",
		hostedServiceSeed + "[deployment.model]\napi_key_url='http://console.example/keys'",
		hostedServiceSeed + "[deployment.model]\napi_key_url='javascript:alert(1)'",
		hostedServiceSeed + "[deployment.model]\nmodel_id='   '",
		hostedServiceSeed + "[deployment.model]\napi_key='not-a-setting'",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		serviceTestFile(t, path, src, 0600)
		if _, err := readServiceInitialConfig(path); err == nil {
			t.Fatal("accepted invalid installation seed")
		}
		if _, err := loadStartupConfig(path, true); err == nil {
			t.Fatal("accepted invalid model config")
		}
	}
}

func TestConversationSharingDeploymentPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deployment.toml")
	for _, tc := range []struct {
		mode, policy string
		valid        bool
	}{
		{"personal", "off", true}, {"personal", "authenticated", false},
		{"multi-user", "authenticated", true}, {"multi-user", "public_links", false},
	} {
		seed := "[deployment]\nmode = '" + tc.mode + "'\nconversation_sharing = '" + tc.policy + "'\n"
		if tc.mode == "multi-user" {
			seed += "[deployment.authentication]\nprovider='local'\n"
		}
		serviceTestFile(t, path, seed, 0600)
		_, installErr := readServiceInitialConfig(path)
		cfg, startErr := readStartupConfig(path, true, false)
		if (installErr == nil) != tc.valid || (startErr == nil) != tc.valid || tc.valid && cfg.Deployment.ConversationSharing != tc.policy {
			t.Errorf("%v: install %v, startup %v", tc, installErr, startErr)
		}
	}
}

func TestConversationSharingInstallDefaults(t *testing.T) {
	const multi = "[deployment]\nmode = 'multi-user'\n"
	const local = "[deployment.authentication]\nprovider = 'local'\n"
	for _, tc := range []struct {
		name, initial, want string
		existing            bool
	}{
		{"local accounts", multi + local, "authenticated", false},
		{"explicitly disabled", multi + "conversation_sharing = 'off'\n" + local, "off", false},
		{"personal", "[deployment]\nmode = 'personal'\n", "", false},
		{"existing without policy", multi + local, "", true},
		{"managed profile", managedProfile + localLoginInstance, "authenticated", false},
		{"disabled profile", managedProfile + "conversation_sharing='off'\n" + localLoginInstance, "off", false},
		{"existing profile", managedProfile + localLoginInstance, "", true},
		{"personal profile", personalProfile, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := serviceRegistration{Platform: "linux", Home: t.TempDir(), UID: os.Getuid(), GID: os.Getgid(), Execution: "srt"}
			input := filepath.Join(t.TempDir(), "initial.toml")
			serviceTestFile(t, input, tc.initial, 0600)
			seed, err := readServiceInitialConfig(input)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(r.Home, "config.toml")
			if tc.existing {
				serviceTestFile(t, path, tc.initial, 0600)
			}
			if err := initializeServiceConfig(r, "/release", seed); err != nil {
				t.Fatal(err)
			}
			if err := initializeServiceConfig(r, "/release", seed); err != nil {
				t.Fatal("interrupted install", err)
			}
			cfg, err := testApplication().readDeployment(path, true, false)
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Deployment.ConversationSharing; got != tc.want {
				t.Fatalf("conversation_sharing = %q, want %q", got, tc.want)
			}
		})
	}
}
