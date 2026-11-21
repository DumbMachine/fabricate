package searchmarketing

// Search Console properties, sitemaps and URL inspection. Shapes follow
// https://developers.google.com/webmaster-tools/v1/api_reference_index:
// int64 counters are JSON strings, empty lists are omitted, and errors use
// Google's {"error":{code,message,status}} envelope.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Permission levels a property entry may carry. Only owners and full users
// may change sitemaps; unverified users can do nothing.
var gscPermissions = map[string]bool{"siteOwner": true, "siteFullUser": true, "siteRestrictedUser": true, "siteUnverifiedUser": true}

func gscError(w http.ResponseWriter, code int, status, message string) {
	write(w, code, map[string]any{"error": map[string]any{"code": code, "message": message, "status": status}})
}

// gscSite returns the property entry for siteUrl when the caller may read it.
func gscSite(state map[string][]map[string]any, siteURL string) (map[string]any, bool) {
	for _, site := range state["sites"] {
		if site["siteUrl"] == siteURL && site["permissionLevel"] != "siteUnverifiedUser" {
			return site, true
		}
	}
	return nil, false
}

func gscDenied(w http.ResponseWriter, siteURL string) {
	gscError(w, 403, "PERMISSION_DENIED", fmt.Sprintf("User does not have sufficient permission for site '%s'. See also: https://support.google.com/webmasters/answer/2451999.", siteURL))
}

// inProperty reports whether a page URL belongs to a property: URL-prefix
// properties match by prefix, domain properties (sc-domain:) by host or any
// subdomain, on either scheme.
func inProperty(siteURL, page string) bool {
	if domain, ok := strings.CutPrefix(siteURL, "sc-domain:"); ok {
		u, err := url.Parse(page)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return false
		}
		host := strings.ToLower(u.Hostname())
		return host == domain || strings.HasSuffix(host, "."+domain)
	}
	return strings.HasPrefix(siteURL, "http") && strings.HasPrefix(page, siteURL)
}

func (s *server) sites(w http.ResponseWriter, r *http.Request) {
	state, ok := s.read(w, r)
	if !ok {
		return
	}
	entries := []map[string]any{}
	for _, site := range state["sites"] {
		entries = append(entries, map[string]any{"siteUrl": site["siteUrl"], "permissionLevel": site["permissionLevel"]})
	}
	if len(entries) == 0 {
		write(w, 200, map[string]any{})
		return
	}
	write(w, 200, map[string]any{"siteEntry": entries})
}

func (s *server) sitemaps(w http.ResponseWriter, r *http.Request) {
	siteURL := r.PathValue("siteUrl")
	state, ok := s.read(w, r)
	if !ok {
		return
	}
	if _, ok := gscSite(state, siteURL); !ok {
		gscDenied(w, siteURL)
		return
	}
	out := []map[string]any{}
	for _, sitemap := range state["sitemaps"] {
		if sitemap["siteUrl"] != siteURL {
			continue
		}
		entry := map[string]any{}
		for k, v := range sitemap {
			if k != "siteUrl" {
				entry[k] = v
			}
		}
		out = append(out, entry)
	}
	if len(out) == 0 {
		write(w, 200, map[string]any{})
		return
	}
	write(w, 200, map[string]any{"sitemap": out})
}

// submitSitemap records a submission. Google fetches the file later, so a
// new entry is pending with no download or counts yet.
func (s *server) submitSitemap(w http.ResponseWriter, r *http.Request) {
	siteURL, feed := r.PathValue("siteUrl"), r.PathValue("feedpath")
	tx, err := s.deps.DB.BeginTx(r.Context(), nil)
	if err != nil {
		write(w, 500, map[string]any{"error": err.Error()})
		return
	}
	defer tx.Rollback()
	var raw string
	if err = tx.QueryRowContext(r.Context(), `SELECT body FROM marketing_state WHERE id=1`).Scan(&raw); err != nil {
		write(w, 500, map[string]any{"error": err.Error()})
		return
	}
	var state map[string][]map[string]any
	if err = json.Unmarshal([]byte(raw), &state); err != nil {
		write(w, 500, map[string]any{"error": err.Error()})
		return
	}
	site, ok := gscSite(state, siteURL)
	if !ok || (site["permissionLevel"] != "siteOwner" && site["permissionLevel"] != "siteFullUser") {
		gscDenied(w, siteURL)
		return
	}
	if !inProperty(siteURL, feed) {
		gscError(w, 400, "INVALID_ARGUMENT", fmt.Sprintf("Sitemap '%s' is not part of property '%s'.", feed, siteURL))
		return
	}
	now := s.deps.Clock.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	found := false
	for _, sitemap := range state["sitemaps"] {
		if sitemap["siteUrl"] == siteURL && sitemap["path"] == feed {
			sitemap["lastSubmitted"], sitemap["isPending"] = now, true
			found = true
		}
	}
	if !found {
		state["sitemaps"] = append(state["sitemaps"], map[string]any{"siteUrl": siteURL, "path": feed, "lastSubmitted": now, "isPending": true, "isSitemapsIndex": false, "warnings": "0", "errors": "0"})
	}
	b, err := json.Marshal(state)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), `UPDATE marketing_state SET body=? WHERE id=1`, string(b))
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		write(w, 500, map[string]any{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) inspect(w http.ResponseWriter, r *http.Request) {
	var in struct {
		InspectionURL string `json:"inspectionUrl"`
		SiteURL       string `json:"siteUrl"`
		LanguageCode  string `json:"languageCode"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.InspectionURL == "" || in.SiteURL == "" {
		gscError(w, 400, "INVALID_ARGUMENT", "inspectionUrl and siteUrl are required.")
		return
	}
	state, ok := s.read(w, r)
	if !ok {
		return
	}
	if _, ok := gscSite(state, in.SiteURL); !ok {
		gscDenied(w, in.SiteURL)
		return
	}
	if !inProperty(in.SiteURL, in.InspectionURL) {
		gscError(w, 400, "INVALID_ARGUMENT", fmt.Sprintf("URL '%s' is not in property '%s'.", in.InspectionURL, in.SiteURL))
		return
	}
	// A URL Google has never seen is a normal answer, not an error.
	result := map[string]any{"verdict": "NEUTRAL", "coverageState": "URL is unknown to Google", "robotsTxtState": "ROBOTS_TXT_STATE_UNSPECIFIED", "indexingState": "INDEXING_STATE_UNSPECIFIED", "pageFetchState": "PAGE_FETCH_STATE_UNSPECIFIED"}
	for _, inspection := range state["inspections"] {
		if inspection["url"] == in.InspectionURL {
			result = map[string]any{}
			for k, v := range inspection {
				if k != "url" {
					result[k] = v
				}
			}
			break
		}
	}
	link := "https://search.google.com/search-console/inspect?resource_id=" + url.QueryEscape(in.SiteURL) + "&id=" + url.QueryEscape(in.InspectionURL)
	write(w, 200, map[string]any{"inspectionResult": map[string]any{"inspectionResultLink": link, "indexStatusResult": result}})
}

// validateSearchConsole checks the optional property, sitemap and inspection
// collections. rows stays required so existing scenarios keep loading.
func validateSearchConsole(state map[string][]map[string]any) error {
	sites := map[string]bool{}
	for _, site := range state["sites"] {
		siteURL, _ := site["siteUrl"].(string)
		level, _ := site["permissionLevel"].(string)
		if siteURL == "" || !gscPermissions[level] {
			return fmt.Errorf("site needs siteUrl and a known permissionLevel")
		}
		if !strings.HasPrefix(siteURL, "sc-domain:") && !strings.HasPrefix(siteURL, "https://") && !strings.HasPrefix(siteURL, "http://") {
			return fmt.Errorf("siteUrl %q is neither a URL-prefix nor a sc-domain property", siteURL)
		}
		sites[siteURL] = true
	}
	for _, sitemap := range state["sitemaps"] {
		siteURL, _ := sitemap["siteUrl"].(string)
		path, _ := sitemap["path"].(string)
		if !sites[siteURL] || !inProperty(siteURL, path) {
			return fmt.Errorf("sitemap %q must belong to a listed site", path)
		}
	}
	for _, inspection := range state["inspections"] {
		page, _ := inspection["url"].(string)
		if page == "" || inspection["verdict"] == nil || inspection["coverageState"] == nil {
			return fmt.Errorf("inspection needs url, verdict and coverageState")
		}
	}
	return nil
}
