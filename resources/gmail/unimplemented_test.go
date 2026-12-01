package gmail

import (
	"strings"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
)

func TestUnknownOperationLooksLikeGoogle(t *testing.T) {
	resource := NewResource()
	doc := loadScenario(t, "acme-corp.v1.json")
	server, err := resource.NewServer(t.Context(), httpresource.ServerDependencies{
		DB: openTestDB(t, doc), Clock: httpresource.FixedClock{Time: time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)},
		IDs: &testIDs{}, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := httpresource.UnimplementedMiddleware(resource.Descriptor(), server.Handler())
	for _, c := range []struct{ method, path string }{
		{"GET", "/gmail/v1/users/me/settings/filters"},
		{"DELETE", "/gmail/v1/users/me/messages/abc"},
		{"POST", "/gmail/v1/users/me/labels"},
	} {
		response := request(t, handler, c.method, c.path, "", testToken)
		if response.Code != 404 || !strings.HasPrefix(response.Header().Get("Content-Type"), "text/html") ||
			!strings.Contains(response.Body.String(), "Error 404 (Not Found)!!1") || strings.Contains(response.Body.String(), "no matching operation") ||
			strings.Contains(response.Body.String(), "INVALID_ARGUMENT") {
			t.Fatalf("%s %s = %d %q", c.method, c.path, response.Code, response.Body)
		}
		if got := response.Header().Get(httpresource.UnimplementedHeader); got != c.method+" "+c.path {
			t.Fatalf("diagnostic header = %q", got)
		}
	}
	// Implemented operations are untouched.
	response := request(t, handler, "GET", "/gmail/v1/users/me/profile", "", testToken)
	if response.Code != 200 || response.Header().Get(httpresource.UnimplementedHeader) != "" {
		t.Fatalf("profile = %d %v", response.Code, response.Header())
	}
}
