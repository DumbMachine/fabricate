package hubspot

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
)

func TestUnknownOperationLooksLikeHubSpot(t *testing.T) {
	resource := NewResource()
	server, err := resource.NewServer(t.Context(), httpresource.ServerDependencies{
		DB: openTestDB(t, extDoc(t, extScenario)), Clock: httpresource.FixedClock{Time: time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)},
		IDs: &testIDs{}, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := httpresource.UnimplementedMiddleware(resource.Descriptor(), server.Handler())
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/crm/v3/properties/contacts"},
		{http.MethodPost, "/crm/v3/objects/contacts/merge"},
		{http.MethodGet, "/crm/v3/schemas"},
	} {
		response := request(t, handler, c.method, c.path, "", testToken)
		body := decode(t, response.Body.String())
		if response.Code != http.StatusNotFound || body["status"] != "error" || body["category"] != "OBJECT_NOT_FOUND" ||
			!regexp.MustCompile(`^[0-9a-f-]{36}$`).MatchString(body["correlationId"].(string)) ||
			strings.Contains(response.Body.String(), "no matching operation") {
			t.Fatalf("%s %s = %d %s", c.method, c.path, response.Code, response.Body)
		}
		if got := response.Header().Get(httpresource.UnimplementedHeader); got != c.method+" "+c.path {
			t.Fatalf("diagnostic header = %q", got)
		}
	}
	// A real operation reporting a genuine 404 is not marked unimplemented.
	response := request(t, handler, http.MethodGet, "/crm/v3/objects/contacts/999999", "", testToken)
	if response.Code != http.StatusNotFound || response.Header().Get(httpresource.UnimplementedHeader) != "" {
		t.Fatalf("missing contact = %d %v", response.Code, response.Header())
	}
}
