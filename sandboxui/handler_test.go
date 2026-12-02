package sandboxui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerServesScenarioPage(t *testing.T) {
	server := httptest.NewServer(Handler(func(resource, scenario string) bool {
		return (resource == "zohodesk" && scenario == "zohodesk.acme-desk.v1") ||
			(resource == "zohocrm" && scenario == "zohocrm.minimal.v1")
	}))
	t.Cleanup(server.Close)

	page := get(t, server.URL+"/apps/zohodesk/zohodesk.acme-desk.v1/")
	body := read(t, page)
	if page.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", page.StatusCode, body)
	}
	if page.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("cache: %s", page.Header.Get("Cache-Control"))
	}
	if !strings.Contains(body, `"scenario":"zohodesk.acme-desk.v1"`) ||
		!strings.Contains(body, `"documentURL":"/api/scenarios/zohodesk.acme-desk.v1/document"`) ||
		!strings.Contains(body, "/apps/assets/") {
		t.Fatalf("page was not the product screen: %s", body[:min(400, len(body))])
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	redirectReq, err := http.NewRequest(http.MethodGet, server.URL+"/apps/zohocrm/zohocrm.minimal.v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	redirect, err := client.Do(redirectReq)
	if err != nil {
		t.Fatal(err)
	}
	redirect.Body.Close()
	if redirect.StatusCode != http.StatusTemporaryRedirect || redirect.Header.Get("Location") != "/apps/zohocrm/zohocrm.minimal.v1/" {
		t.Fatalf("redirect %d %s", redirect.StatusCode, redirect.Header.Get("Location"))
	}

	for _, path := range []string{
		"/apps/gmail/gmail.minimal.v1/",
		"/apps/zohodesk/zohodesk.missing.v1/",
		"/apps/../etc/passwd",
		"/apps/zohodesk/zohodesk.acme-desk.v1/extra",
	} {
		response := get(t, server.URL+path)
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status %d", path, response.StatusCode)
		}
	}

	request, err := http.NewRequest(http.MethodPost, server.URL+"/apps/zohodesk/zohodesk.acme-desk.v1/", nil)
	if err != nil {
		t.Fatal(err)
	}
	posted, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	posted.Body.Close()
	if posted.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("post status %d", posted.StatusCode)
	}
}

func TestUIScenariosStayOutOfAPIResources(t *testing.T) {
	docs, err := Documents()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, doc := range docs {
		if doc.Resource == "zohodesk" {
			t.Fatalf("desk scenario %s belongs to the API resource", doc.ID)
		}
		if doc.ID == "zohocrm.acme-pipeline.v1" && doc.Resource == "zohocrm" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing zohocrm.acme-pipeline.v1")
	}
	if _, ok := Lookup("zohodesk.acme-desk.v1"); ok {
		t.Fatal("desk scenario leaked into the UI catalog")
	}
	if LivePath("gmail", "gmail.minimal.v1", "box", "gmail") != "/apps/gmail/gmail.minimal.v1/?sandbox=box&service=gmail" {
		t.Fatalf("gmail live path %s", LivePath("gmail", "gmail.minimal.v1", "box", "gmail"))
	}
	if LivePath("zohocrm", "zohocrm.minimal.v1", "box", "crm") != "/apps/zohocrm/zohocrm.minimal.v1/?sandbox=box&service=crm" {
		t.Fatalf("live path %s", LivePath("zohocrm", "zohocrm.minimal.v1", "box", "crm"))
	}
}

func get(t *testing.T, url string) *http.Response {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func read(t *testing.T, response *http.Response) string {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
