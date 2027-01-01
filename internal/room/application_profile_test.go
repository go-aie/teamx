package room

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const personalProfile = "[profile]\nversion=1\nbundles=['personal']\n"
const managedProfile = "[profile]\nversion=1\nbundles=['managed']\n"
const localLoginInstance = "[[profile.instances]]\nid='login'\nplugin='teamx/auth/local'\n"
const externalLoginInstance = "[[profile.instances]]\nid='login'\nplugin='teamx/auth/opencsg'\n[profile.instances.config]\nissuer='https://iam.example/'\nclient_id='client'\n"
const gatewayInstance = "[[profile.instances]]\nid='gateway'\nplugin='teamx/model-gateway/opencsg'\n[profile.instances.config]\nhub_origin='https://hub.example'\n"

func TestApplicationProfileEquivalentDeployment(t *testing.T) {
	const managed = "[deployment]\nmode='multi-user'\n"
	const policies = `conversation_sharing='authenticated'
[deployment.resources]
spaces=8
active_spaces_per_user=2
[deployment.gitlab]
enabled=true
[deployment.model]
base_url='https://models.example/v1'
model_id='example'
[deployment.network]
policy='allowlist'
allowed_domains=['docs.example']
[deployment.execution]
kind='srt'
manifest='/private/manifest'
`
	const parameters = "allowed_subjects=['alice']\nsession_max_age='4h'\nclient_secret_file='/private/secret'\n"
	for _, tc := range []struct{ name, legacy, profile string }{
		{"personal", "[deployment]\nmode='personal'\n", personalProfile},
		{"explicit users", "[deployment]\nmode='personal'\n", "[profile]\nversion=1\nbundles=[]\n[[profile.instances]]\nid='owner'\nplugin='teamx/users/personal'\n"},
		{"local", managed + "[deployment.authentication]\nprovider='local'\nsession_max_age='2h'\n", managedProfile + localLoginInstance + "[profile.instances.config]\nsession_max_age='2h'\n"},
		{"external", managed + policies + "[deployment.authentication]\nprovider='opencsg'\nissuer='https://iam.example/'\nclient_id='client'\nhub_origin='https://hub.example'\n" + parameters, managedProfile + strings.ReplaceAll(policies, "deployment.", "profile.") + gatewayInstance + externalLoginInstance + parameters},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := testApplication()
			read := func(input string) startupConfig {
				c, err := app.readDeployment(writeStartupConfig(t, t.TempDir(), input), true, false)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			a, b := read(tc.legacy), read(tc.profile)
			if !reflect.DeepEqual(a.Deployment, b.Deployment) || a.login.Source("install") != b.login.Source("install") || a.login.SupportsGateway() != b.login.SupportsGateway() || (a.login.Local != nil) != (b.login.Local != nil) || (a.login.Open != nil) != (b.login.Open != nil) {
				t.Fatal("different deployment selection")
			}
		})
	}
}

func TestApplicationProfileRejectsInvalidSelection(t *testing.T) {
	const private = "private-value"
	for name, input := range map[string]string{
		"empty legacy":              "[deployment]\n" + personalProfile,
		"empty profile":             "[deployment]\nmode='personal'\n[profile]\n",
		"empty selection":           "[profile]\nversion=1\nbundles=[]\ninstances=[]",
		"unknown version":           strings.Replace(personalProfile, "=1", "=2", 1),
		"unknown bundle":            strings.Replace(personalProfile, "personal", private, 1),
		"duplicate users":           personalProfile + "[[profile.instances]]\nid='other'\nplugin='teamx/users/personal'\n",
		"missing login":             managedProfile,
		"personal login":            personalProfile + localLoginInstance,
		"personal gateway":          personalProfile + gatewayInstance,
		"duplicate login":           managedProfile + localLoginInstance + strings.Replace(localLoginInstance, "'login'", "'other'", 1),
		"duplicate id":              managedProfile + strings.Replace(localLoginInstance, "'login'", "'users'", 1),
		"no id":                     managedProfile + strings.Replace(localLoginInstance, "'login'", "''", 1),
		"local LAN":                 "[server]\naccess_mode='lan'\n" + managedProfile + localLoginInstance,
		"disabled login":            "[access]\nlogin_enabled=false\n" + managedProfile + localLoginInstance,
		"missing gateway origin":    managedProfile + externalLoginInstance + "allow_all_authenticated=true\n" + strings.Replace(gatewayInstance, "https://hub.example", "", 1),
		"no admission":              managedProfile + externalLoginInstance,
		"local external parameters": managedProfile + localLoginInstance + "[profile.instances.config]\nissuer=''\n",
		"local gateway":             managedProfile + localLoginInstance + gatewayInstance,
		"unknown plugin":            managedProfile + strings.Replace(localLoginInstance, "local", private, 1),
		"wrong type":                managedProfile + externalLoginInstance + "allowed_subjects='private-value'\n",
		"unknown parameter":         managedProfile + externalLoginInstance + "client_secret='private-value'\nallow_all_authenticated=true\n",
		"provider override":         managedProfile + localLoginInstance + "[profile.instances.config]\nprovider='local'\n",
		"unknown policy":            personalProfile + "mode='personal'\n",
		"managed native":            managedProfile + localLoginInstance + "[profile.execution]\nkind='native'\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := testApplication().readDeployment(writeStartupConfig(t, t.TempDir(), input), true, false)
			if err == nil || strings.Contains(err.Error(), private) {
				t.Fatal("invalid selection accepted or disclosed input", err)
			}
		})
	}
}

func TestApplicationProfilePreflightBeforeBundleRefresh(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	release := testServerRelease(t, root, "selected")
	selectTestRelease(t, root, release)
	path := writeStartupConfig(t, home, managedProfile+localLoginInstance)
	for _, args := range [][]string{{"serve", "--server-root", root, "--home", home}, {"init", "--bundle-root", release, "--home", home}} {
		err := (Application{}).Run(args, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "profile.instances") {
			t.Fatal("missing login not diagnosed", err)
		}
		for _, name := range []string{filepath.Join(root, "installation.json"), teamDefaultsPath(path), filepath.Join(home, "auth")} {
			if _, err := os.Lstat(name); !os.IsNotExist(err) {
				t.Fatal("preflight modified deployment", name)
			}
		}
	}
}
