package codex

import (
	"slices"
	"testing"
)

func TestSystemWebProxy(t *testing.T) {
	const raw = `<dictionary> {
  ExceptionsList : <array> {
    0 : localhost
    1 : *.example.org
  }
  HTTPEnable : 1
  HTTPPort : 8080
  HTTPProxy : proxy.example.org
  HTTPSEnable : 1
  HTTPSPort : 8888
  HTTPSProxy : ::1
  SOCKSEnable : 1
}`
	want := []string{"http_proxy=http://proxy.example.org:8080", "https_proxy=http://[::1]:8888", "no_proxy=localhost,*.example.org"}
	if got := webProxyEnv(raw, false); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if got := webProxyEnv(raw, true); !slices.Equal(got, want[:2]) {
		t.Fatal(got)
	}
	for _, settings := range []string{raw + "\nProxyAutoConfigEnable : 1", "HTTPSEnable : 1\nHTTPSProxy : invalid/path\nHTTPSPort : 80", "HTTPSProxy : host\nHTTPSPort : 443"} {
		if got := webProxyEnv(settings, false); len(got) > 0 {
			t.Fatal(got)
		}
	}
}
