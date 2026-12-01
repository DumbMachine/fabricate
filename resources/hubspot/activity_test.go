package hubspot

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

func TestFollowupsScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "acme-followups.v1.json")
	codec := scenarioCodec{}
	if err := codec.Validate(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	dumped, err := codec.Dump(context.Background(), openTestDB(t, doc), doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(doc)
	after, _ := scenario.CanonicalJSON(dumped)
	if string(before) != string(after) {
		t.Fatalf("load/dump changed the baseline:\nbefore=%s\nafter=%s", before, after)
	}
}

// A rep's follow-up reads who owns the deal, its stages, its contacts and
// what was said, then moves it on.
func TestFollowupsOwnersPipelinesAndDealContext(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-followups.v1.json")), &testIDs{})
	expect := func(method, path, body string, status int, contains ...string) string {
		t.Helper()
		response := request(t, handler, method, path, body, testToken)
		if response.Code != status {
			t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body.String())
		}
		for _, want := range contains {
			if !strings.Contains(response.Body.String(), want) {
				t.Fatalf("%s %s lacks %s: %s", method, path, want, response.Body.String())
			}
		}
		return response.Body.String()
	}
	expect(http.MethodGet, "/crm/v3/owners?email=riya.kapoor@acme.example", "", http.StatusOK, `"id":"7001"`, `"Enterprise sales"`)
	if got := expect(http.MethodGet, "/crm/v3/owners", "", http.StatusOK); strings.Count(got, `"email"`) != 3 {
		t.Fatalf("owners = %s", got)
	}
	expect(http.MethodGet, "/crm/v3/owners/4242", "", http.StatusNotFound, "owner not found")
	expect(http.MethodGet, "/crm/v3/pipelines/deals/default", "", http.StatusOK, `"qualifiedtobuy"`, `"Sales Pipeline"`)
	expect(http.MethodGet, "/crm/v3/pipelines/0-5", "", http.StatusOK, `"Support Pipeline"`)
	expect(http.MethodGet, "/crm/v3/pipelines/widgets", "", http.StatusBadRequest, "unknown object type")

	expect(http.MethodGet, "/crm/v4/objects/deals/303/associations/contacts", "", http.StatusOK, `"toObjectId":109`)
	expect(http.MethodGet, "/crm/v4/objects/deals/303/associations/notes", "", http.StatusOK, `"toObjectId":501`)
	expect(http.MethodPatch, "/crm/v3/objects/deals/303", `{"properties":{"dealstage":"qualifiedtobuy"}}`, http.StatusOK, `"qualifiedtobuy"`)
}

func TestTwoHubSpotInstancesKeepOwnersSeparate(t *testing.T) {
	doc := loadScenario(t, "acme-followups.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	if r := request(t, first, http.MethodPatch, "/crm/v3/objects/deals/303", `{"properties":{"dealstage":"closedwon"}}`, testToken); r.Code != http.StatusOK {
		t.Fatalf("update = %d", r.Code)
	}
	if r := request(t, second, http.MethodGet, "/crm/v3/objects/deals/303", "", testToken); !strings.Contains(r.Body.String(), "appointmentscheduled") {
		t.Fatalf("second instance changed: %s", r.Body.String())
	}
}
