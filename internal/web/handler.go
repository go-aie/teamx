package web

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// ShareAsset is the complete static dependency set of the standalone reader.
// The deployment router still owns origin checks and all data routes.
func ShareAsset(path string) bool {
	switch path {
	case "/share", "/ui/share.mjs", "/ui/share-links.mjs", "/ui/theme.js", "/ui/brand-mark.svg",
		"/ui/styles/theme.css", "/ui/styles/base.css", "/ui/styles/controls.css",
		"/ui/styles/conversation.css", "/ui/styles/responsive.css", "/ui/styles/browser.css",
		"/ui/styles/conversation-reader.css", "/ui/features/conversation-reader.mjs",
		"/ui/tooltips.mjs", "/ui/read-state.mjs", "/ui/features/document-reader.mjs",
		"/ui/features/message-row.mjs", "/ui/avatars.mjs", "/ui/icons.mjs", "/ui/time.mjs",
		"/ui/vendor/temporal.mjs", "/ui/vendor/jsbi.mjs", "/ui/markdown.mjs", "/ui/vendor/marked.mjs",
		"/ui/client.mjs", "/ui/attachment-drafts.mjs", "/ui/random-id.mjs",
		"/ui/session.mjs", "/ui/room-links.mjs", "/ui/collaboration-links.mjs",
		"/ui/workspace-file-path.mjs", "/ui/space-context.mjs", "/ui/space-management.mjs",
		"/ui/dialogs.mjs", "/ui/agent-names.mjs", "/ui/features/browser-navigation.mjs",
		"/ui/features/conversation-share-files.mjs", "/ui/features/conversation-share-tasks.mjs", "/ui/features/task-panel.mjs",
		"/ui/features/collaboration-presentation.mjs", "/ui/features/collaboration-graph.mjs",
		"/ui/features/collaboration-topology.mjs", "/ui/styles/collaboration.css",
		"/ui/styles/conversation-share-tasks.css":
		return true
	}
	return false
}

// Serve writes a static UI response and reports whether the path was handled.
// API routes, unknown assets, and non-public files are left to the caller.
func Serve(w http.ResponseWriter, r *http.Request) bool {
	file, contentType := "", ""
	switch r.URL.Path {
	case "/share":
		file, contentType = "assets/share.html", "text/html; charset=utf-8"
	case "/authentication-recovery":
		file, contentType = "assets/authentication-recovery.html", "text/html; charset=utf-8"
	case "/space-loading":
		file, contentType = "assets/space-loading.html", "text/html; charset=utf-8"
	case "/admin":
		file, contentType = "assets/admin.html", "text/html; charset=utf-8"
	case "/access":
		file, contentType = "assets/access.html", "text/html; charset=utf-8"
	case "/":
		file, contentType = "assets/index.html", "text/html; charset=utf-8"
	default:
		if !strings.HasPrefix(r.URL.Path, "/ui/") {
			return false
		}
		name := strings.TrimPrefix(r.URL.Path, "/ui/")
		if !fs.ValidPath(name) {
			return false
		}
		switch path.Ext(name) {
		case ".css":
			contentType = "text/css; charset=utf-8"
		case ".js", ".mjs":
			contentType = "text/javascript; charset=utf-8"
		case ".svg":
			contentType = "image/svg+xml"
		default:
			return false
		}
		file = "assets/" + name
	}
	data, err := files.ReadFile(file)
	if err != nil {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "GET or HEAD required", http.StatusMethodNotAllowed)
		return true
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' blob:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
	if r.URL.Path == "/share" {
		w.Header().Set("Referrer-Policy", "no-referrer")
	}
	if r.URL.Path == "/admin" || r.URL.Path == "/share" {
		w.Header().Set("Cache-Control", "no-store")
	}
	if r.URL.Path == "/authentication-recovery" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusServiceUnavailable)
		if r.Method == http.MethodGet {
			_, _ = w.Write(data)
		}
		return true
	}
	http.ServeContent(w, r, file, time.Time{}, bytes.NewReader(data))
	return true
}
