package sandboxui

import (
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:ui
var uiFiles embed.FS

// Allow reports whether resource has a product screen for scenarioID.
type Allow func(resource, scenarioID string) bool

type bootstrap struct {
	Resource    string `json:"resource"`
	DisplayName string `json:"displayName"`
	Scenario    string `json:"scenario"`
	DocumentURL string `json:"documentURL"`
}

// Handler serves product screens under /apps/.
func Handler(allow Allow) http.Handler {
	if allow == nil {
		allow = func(string, string) bool { return false }
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		clean := cleanPath(r.URL.Path)
		if clean == "" {
			http.NotFound(w, r)
			return
		}
		if asset, ok := strings.CutPrefix(clean, "assets/"); ok {
			serveFile(w, r, "assets/"+asset)
			return
		}
		resource, scenario, ok := splitAppPath(clean)
		if !ok || !validID(resource) || !validScenario(scenario) || !Has(resource) || !allow(resource, scenario) {
			http.NotFound(w, r)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/") {
			target := AppPath(resource, scenario)
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusTemporaryRedirect)
			return
		}
		serveApp(w, r, resource, scenario)
	})
}

func serveApp(w http.ResponseWriter, r *http.Request, resource, scenario string) {
	raw, err := fs.ReadFile(uiFiles, "ui/"+resource+"/index.html")
	if err != nil {
		http.Error(w, "product screen unavailable", http.StatusInternalServerError)
		return
	}
	app, _ := LookupApp(resource)
	page, err := inject(string(raw), bootstrap{
		Resource:    resource,
		DisplayName: app.DisplayName,
		Scenario:    scenario,
		DocumentURL: "/api/scenarios/" + scenario + "/document",
	})
	if err != nil {
		http.Error(w, "product screen unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, page)
	}
}

func inject(page string, cfg bootstrap) (string, error) {
	const marker = `id="fabricate-sandbox-ui">`
	start := strings.Index(page, marker)
	if start < 0 {
		return "", errBootstrap
	}
	start += len(marker)
	end := strings.Index(page[start:], "</script>")
	if end < 0 {
		return "", errBootstrap
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return page[:start] + string(raw) + page[start+end:], nil
}

func serveFile(w http.ResponseWriter, r *http.Request, name string) {
	if !validFile(name) {
		http.NotFound(w, r)
		return
	}
	file, err := uiFiles.Open("ui/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	seeker, ok := file.(io.ReadSeeker)
	if !ok {
		http.Error(w, "product screen unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, info.Name(), info.ModTime(), seeker)
}

func cleanPath(raw string) string {
	if !strings.HasPrefix(raw, "/apps/") {
		return ""
	}
	trimmed := strings.TrimPrefix(raw, "/apps/")
	if trimmed == "" || strings.Contains(trimmed, "\\") || strings.Contains(trimmed, "..") {
		return ""
	}
	return strings.Trim(trimmed, "/")
}

func splitAppPath(clean string) (resource, scenario string, ok bool) {
	resource, scenario, ok = strings.Cut(clean, "/")
	if !ok || resource == "" || scenario == "" || strings.Contains(scenario, "/") {
		return "", "", false
	}
	return resource, scenario, true
}

func validID(value string) bool {
	if value == "" || len(value) > 64 {
		return false
	}
	for _, c := range value {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func validScenario(value string) bool {
	if value == "" || len(value) > 200 {
		return false
	}
	for _, c := range value {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func validFile(name string) bool {
	if name == "" || strings.Contains(name, "..") || strings.HasPrefix(name, "/") {
		return false
	}
	return true
}

var errBootstrap = errString("sandbox ui: index is missing the bootstrap script")

type errString string

func (e errString) Error() string { return string(e) }
