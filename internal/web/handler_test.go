package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"regexp"
	"strings"
	"testing"
)

func TestAssets(t *testing.T) {
	err := fs.WalkDir(files, "assets", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		asset := "/ui/" + strings.TrimPrefix(name, "assets/")
		var contentType string
		wantStatus := http.StatusOK
		switch path.Ext(name) {
		case ".html":
			asset, contentType = "/", "text/html"
			if name == "assets/share.html" {
				asset = "/share"
			}
			if name == "assets/space-loading.html" {
				asset = "/space-loading"
			}
			if name == "assets/admin.html" {
				asset = "/admin"
			}
			if name == "assets/access.html" {
				asset = "/access"
			}
			if name == "assets/authentication-recovery.html" {
				asset, wantStatus = "/authentication-recovery", http.StatusServiceUnavailable
			}
		case ".css":
			contentType = "text/css"
		case ".js", ".mjs":
			contentType = "text/javascript"
		case ".svg":
			contentType = "image/svg+xml"
		default:
			t.Fatalf("unexpected embedded asset: %s", name)
		}
		response := httptest.NewRecorder()
		if !Serve(response, httptest.NewRequest(http.MethodGet, asset, nil)) ||
			response.Code != wantStatus || response.Body.Len() == 0 ||
			!strings.Contains(response.Header().Get("Content-Type"), contentType) || !strings.Contains(response.Header().Get("Content-Security-Policy"), "img-src 'self' blob:;") ||
			!strings.Contains(response.Header().Get("Content-Security-Policy"), "script-src 'self';") {
			t.Fatalf("asset %s: %d, %v", asset, response.Code, response.Header())
		}
		if asset == "/share" && (response.Header().Get("Cache-Control") != "no-store" || response.Header().Get("Referrer-Policy") != "no-referrer") {
			t.Fatal("sharing page must not be cached or send referrers")
		}
		want, err := files.ReadFile(name)
		if err != nil || response.Body.String() != string(want) {
			t.Fatalf("asset %s does not match embedded source: %v", asset, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The browser loads the entry point, its imports and CSS separately. Check the
// real embedded graph so a missing nested route cannot hide behind DOM mocks.
func TestWebAssetReferences(t *testing.T) {
	refs := regexp.MustCompile(`(?m)(?:\bfrom\s*|\bimport\s*|@import\s+url\(|(?:src|href)=)["']((?:/ui/|\.\.?/)[^"']+)["']`)
	links := make(map[string][]string)
	err := fs.WalkDir(files, "assets", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		base, _ := url.Parse("http://teamx.local/ui/" + strings.TrimPrefix(name, "assets/"))
		links[base.Path] = nil
		for _, match := range refs.FindAllSubmatch(data, -1) {
			ref, err := url.Parse(string(match[1]))
			if err != nil {
				t.Fatal(err)
			}
			asset := base.ResolveReference(ref).Path
			links[base.Path] = append(links[base.Path], asset)
			response := httptest.NewRecorder()
			if !Serve(response, httptest.NewRequest(http.MethodGet, asset, nil)) || response.Code != http.StatusOK {
				t.Fatalf("%s references unavailable asset %s", name, asset)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A signed-out reader can load exactly the resources reachable from /share.
	reachable := map[string]bool{}
	var visit func(string)
	visit = func(asset string) {
		if reachable[asset] {
			return
		}
		reachable[asset] = true
		for _, child := range links[asset] {
			visit(child)
		}
	}
	visit("/ui/share.html")
	delete(reachable, "/ui/share.html")
	if !ShareAsset("/share") || ShareAsset("/v1/share/messages") || ShareAsset("/ui/application.mjs") {
		t.Fatal("incorrect share entry points")
	}
	for asset := range reachable {
		if !ShareAsset(asset) {
			t.Errorf("share resource requires login: %s", asset)
		}
	}
	for asset := range links {
		if ShareAsset(asset) && !reachable[asset] {
			t.Errorf("unneeded share resource: %s", asset)
		}
	}
	for _, asset := range []string{"/ui/missing.mjs", "/ui/features", "/ui/../handler.go", "/ui/vendor/marked-LICENSE.md", "/ui/index.html"} {
		if Serve(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, asset, nil)) {
			t.Fatalf("unexpected public asset: %s", asset)
		}
	}
}
