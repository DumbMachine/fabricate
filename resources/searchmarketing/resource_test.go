package searchmarketing

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	_ "modernc.org/sqlite"
)

type secrets struct{}

func (secrets) Get(context.Context, string) (string, error) { return "synthetic", nil }

type ids struct{ next int }

func (i *ids) Next(context.Context, string) (string, error) { i.next++; return fmt.Sprint(i.next), nil }
func fixture(t *testing.T, id string) (*Resource, *sql.DB, httpresource.Server) {
	t.Helper()
	r := New(id)
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "state.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	c := r.Scenarios()
	if e = c.Initialize(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	d, e := r.Scenario(id + ".fitfoodie.v1")
	if e != nil {
		t.Fatal(e)
	}
	if e = c.Load(context.Background(), db, d); e != nil {
		t.Fatal(e)
	}
	s, e := r.NewServer(context.Background(), httpresource.ServerDependencies{DB: db, Clock: httpresource.FixedClock{Time: time.Date(2026, 10, 15, 10, 0, 0, 0, time.UTC)}, IDs: &ids{}, Secrets: secrets{}})
	if e != nil {
		t.Fatal(e)
	}
	return r, db, s
}
func request(s httpresource.Server, method, path, body string) *httptest.ResponseRecorder {
	q := httptest.NewRequest(method, path, strings.NewReader(body))
	q.Header.Set("Authorization", "Bearer synthetic")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, q)
	return w
}
func TestScenarioRoundtripAndIsolation(t *testing.T) {
	for _, id := range []string{"search-console", "serp", "wordpress"} {
		t.Run(id, func(t *testing.T) {
			r, db, s := fixture(t, id)
			doc, _ := r.Scenario(id + ".fitfoodie.v1")
			dump, e := r.Scenarios().Dump(context.Background(), db, doc.Metadata())
			if e != nil {
				t.Fatal(e)
			}
			a, _ := json.Marshal(json.RawMessage(doc.State))
			var x, y any
			json.Unmarshal(a, &x)
			json.Unmarshal(dump.State, &y)
			aa, _ := json.Marshal(x)
			bb, _ := json.Marshal(y)
			if string(aa) != string(bb) {
				t.Fatal("roundtrip changed state")
			}
			doc.State = json.RawMessage(`{"unsupported":[]}`)
			if r.Scenarios().Validate(context.Background(), doc) == nil {
				t.Fatal("accepted unsupported state")
			}
			if id == "wordpress" {
				for _, post := range []string{"1", "2"} {
					w := request(s, "POST", "/wp-json/wp/v2/posts/"+post, `{"title":"Reviewed title"}`)
					if w.Code != 200 {
						t.Fatal(w.Code, w.Body.String())
					}
					w = request(s, "GET", "/wp-json/wp/v2/posts/"+post, "")
					if !strings.Contains(w.Body.String(), "Reviewed title") {
						t.Fatal(w.Body.String())
					}
				}
				_, _, other := fixture(t, id)
				w := request(other, "GET", "/wp-json/wp/v2/posts/1", "")
				if strings.Contains(w.Body.String(), "Reviewed title") {
					t.Fatal("mutation crossed instance")
				}
			}
		})
	}
}
func TestReadAPIsAndUnsupportedSurfaces(t *testing.T) {
	_, _, gsc := fixture(t, "search-console")
	url := "/webmasters/v3/sites/https%3A%2F%2Ffitfoodiefinds.com%2F/searchAnalytics/query"
	w := request(gsc, "POST", url, `{"startDate":"2026-09-11","endDate":"2026-10-08","dimensions":["page","query"]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"clicks":1484`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request(gsc, "POST", url, `{"startDate":"2026-09-11","endDate":"2026-10-08","dimensions":["device"]}`)
	if w.Code != 400 {
		t.Fatal("unsupported dimension", w.Code)
	}
	_, _, serp := fixture(t, "serp")
	for _, q := range []string{"best beef chili recipe", "overnight oats"} {
		w = request(serp, "POST", "/v3/serp/google/organic/live/advanced", `[{"keyword":"`+q+`","location_code":2840,"language_code":"en"}]`)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "ai_overview") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w = request(serp, "POST", "/v3/serp/google/organic/live/advanced", `[{"keyword":"unsupported","location_code":2840,"language_code":"en"}]`)
	if w.Code != 422 {
		t.Fatal(w.Code)
	}
	w = request(serp, "DELETE", "/v3/serp/google/organic/live/advanced", "")
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
}

// acmeConsole loads the multi-property Search Console scenario into a fresh
// sandbox; each call is an isolated instance.
func acmeConsole(t *testing.T) httpresource.Server {
	t.Helper()
	r := New("search-console")
	db, e := sql.Open("sqlite", filepath.Join(t.TempDir(), "state.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	c := r.Scenarios()
	d, e := r.Scenario("search-console.acme-site.v1")
	if e == nil {
		e = c.Initialize(context.Background(), db)
	}
	if e == nil {
		e = c.Load(context.Background(), db, d)
	}
	if e != nil {
		t.Fatal(e)
	}
	s, e := r.NewServer(context.Background(), httpresource.ServerDependencies{DB: db, Clock: httpresource.FixedClock{Time: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}, IDs: &ids{}, Secrets: secrets{}})
	if e != nil {
		t.Fatal(e)
	}
	return s
}

func TestSearchConsolePropertiesSitemapsAndInspection(t *testing.T) {
	gsc := acmeConsole(t)
	domain := "/webmasters/v3/sites/" + url.PathEscape("sc-domain:acme-goods.com")
	shop := "/webmasters/v3/sites/" + url.PathEscape("https://shop.acme-goods.com/")

	w := request(gsc, "GET", "/webmasters/v3/sites", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"siteUrl":"sc-domain:acme-goods.com"`) || !strings.Contains(w.Body.String(), `"permissionLevel":"siteRestrictedUser"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request(gsc, "GET", domain+"/sitemaps", "")
	if w.Code != 200 || strings.Count(w.Body.String(), `"path"`) != 2 || !strings.Contains(w.Body.String(), `"submitted":"5"`) || strings.Contains(w.Body.String(), "siteUrl") {
		t.Fatal(w.Code, w.Body.String())
	}
	// A property with no sitemaps answers an empty object, as Google does.
	if w = request(gsc, "GET", shop+"/sitemaps", ""); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "{}" {
		t.Fatal(w.Code, w.Body.String())
	}

	// Owners may submit; the new sitemap is pending until Google fetches it.
	feed := url.PathEscape("https://acme-goods.com/blog/sitemap.xml")
	if w = request(gsc, "PUT", domain+"/sitemaps/"+feed, ""); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request(gsc, "GET", domain+"/sitemaps", "")
	if !strings.Contains(w.Body.String(), `"path":"https://acme-goods.com/blog/sitemap.xml"`) || !strings.Contains(w.Body.String(), `"lastSubmitted":"2026-11-20T09:00:00.000Z"`) {
		t.Fatal(w.Body.String())
	}
	// Restricted users, unverified or unknown properties, and sitemaps outside
	// the property all fail explicitly.
	for path, want := range map[string]int{
		shop + "/sitemaps/" + url.PathEscape("https://shop.acme-goods.com/sitemap.xml"):                                                                     403,
		"/webmasters/v3/sites/" + url.PathEscape("https://unverified.example.com/") + "/sitemaps/" + url.PathEscape("https://unverified.example.com/s.xml"): 403,
		"/webmasters/v3/sites/" + url.PathEscape("https://stranger.example/") + "/sitemaps/" + url.PathEscape("https://stranger.example/s.xml"):             403,
		domain + "/sitemaps/" + url.PathEscape("https://elsewhere.example/sitemap.xml"):                                                                     400,
	} {
		if w = request(gsc, "PUT", path, ""); w.Code != want || !strings.Contains(w.Body.String(), `"status"`) {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}

	inspect := func(site, page string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"inspectionUrl": page, "siteUrl": site})
		return request(gsc, "POST", "/v1/urlInspection/index:inspect", string(body))
	}
	for page, coverage := range map[string]string{
		"https://acme-goods.com/":                   "Submitted and indexed",
		"https://acme-goods.com/pricing/":           "Duplicate, Google chose different canonical than user",
		"https://docs.acme-goods.com/setup":         "Page with redirect",
		"https://acme-goods.com/never-linked-page/": "URL is unknown to Google",
	} {
		w = inspect("sc-domain:acme-goods.com", page)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"coverageState":"`+coverage+`"`) || !strings.Contains(w.Body.String(), "inspectionResultLink") {
			t.Fatal(page, w.Code, w.Body.String())
		}
	}
	// Restricted users may inspect their own property.
	if w = inspect("https://shop.acme-goods.com/", "https://shop.acme-goods.com/cart"); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = inspect("https://shop.acme-goods.com/", "https://acme-goods.com/"); w.Code != 400 {
		t.Fatal("inspected a URL outside the property", w.Code)
	}
	if w = inspect("https://stranger.example/", "https://stranger.example/"); w.Code != 403 {
		t.Fatal("inspected an unlisted property", w.Code)
	}
	if w = request(gsc, "POST", "/v1/urlInspection/index:inspect", `{"inspectionUrl":"https://acme-goods.com/","siteUrl":"sc-domain:acme-goods.com","extra":1}`); w.Code != 400 {
		t.Fatal("accepted an unknown request field", w.Code)
	}

	// Search analytics works on a domain property across its subdomains,
	// and refuses a property the caller cannot read.
	w = request(gsc, "POST", domain+"/searchAnalytics/query", `{"startDate":"2026-11-01","endDate":"2026-11-15","dimensions":["PAGE"],"dimensionFilterGroups":[{"groupType":"AND","filters":[{"dimension":"QUERY","operator":"EQUALS","expression":"acme goods setup"}]}]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "docs.acme-goods.com") || strings.Contains(w.Body.String(), "shop.acme-goods.com") {
		t.Fatal("uppercase enums", w.Code, w.Body.String())
	}
	w = request(gsc, "POST", domain+"/searchAnalytics/query", `{"startDate":"2026-11-01","endDate":"2026-11-15","dimensions":["page"]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "docs.acme-goods.com") || !strings.Contains(w.Body.String(), "shop.acme-goods.com") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = request(gsc, "POST", "/webmasters/v3/sites/"+url.PathEscape("https://stranger.example/")+"/searchAnalytics/query", `{"startDate":"2026-11-01","endDate":"2026-11-15","dimensions":["page"]}`); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Operations outside the bounded surface fail instead of guessing.
	if w = request(gsc, "DELETE", domain+"/sitemaps/"+feed, ""); w.Code != 405 {
		t.Fatal("unsupported delete", w.Code)
	}
	if w = request(gsc, "PUT", domain, ""); w.Code != 405 && w.Code != 404 {
		t.Fatal("unsupported sites.add", w.Code)
	}
}

func TestSearchConsoleSubmissionsStayInTheirSandbox(t *testing.T) {
	first, second := acmeConsole(t), acmeConsole(t)
	domain := "/webmasters/v3/sites/" + url.PathEscape("sc-domain:acme-goods.com")
	feed := url.PathEscape("https://acme-goods.com/news-sitemap.xml")
	if w := request(first, "PUT", domain+"/sitemaps/"+feed, ""); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(second, "GET", domain+"/sitemaps", ""); strings.Contains(w.Body.String(), "news-sitemap") {
		t.Fatal("submission crossed sandboxes")
	}
}

func TestSearchConsoleRejectsInvalidProperties(t *testing.T) {
	r := New("search-console")
	doc, _ := r.Scenario("search-console.acme-site.v1")
	for _, state := range []string{
		`{"rows":[],"sites":[{"siteUrl":"acme-goods.com","permissionLevel":"siteOwner"}]}`,
		`{"rows":[],"sites":[{"siteUrl":"sc-domain:acme-goods.com","permissionLevel":"admin"}]}`,
		`{"rows":[],"sites":[{"siteUrl":"sc-domain:acme-goods.com","permissionLevel":"siteOwner"}],"sitemaps":[{"siteUrl":"sc-domain:acme-goods.com","path":"https://other.example/s.xml"}]}`,
		`{"rows":[],"inspections":[{"url":"https://acme-goods.com/"}]}`,
	} {
		doc.State = json.RawMessage(state)
		if r.Scenarios().Validate(context.Background(), doc) == nil {
			t.Fatalf("accepted %s", state)
		}
	}
}
