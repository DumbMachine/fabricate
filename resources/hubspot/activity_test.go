package hubspot

import (
	"context"
	"encoding/json"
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

func TestFollowupsScenarioRejectsDanglingReferences(t *testing.T) {
	doc := loadScenario(t, "acme-followups.v1.json")
	var state map[string]any
	if err := json.Unmarshal(doc.State, &state); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(map[string]any){
		"association to a missing contact": func(s map[string]any) {
			s["associations"] = append(s["associations"].([]any), map[string]any{
				"from": map[string]any{"type": "deals", "id": "301"}, "to": map[string]any{"type": "contacts", "id": "999"}})
		},
		"owner that does not exist": func(s map[string]any) {
			s["deals"].([]any)[0].(map[string]any)["properties"].(map[string]any)["hubspot_owner_id"] = "9999"
		},
	} {
		t.Run(name, func(t *testing.T) {
			var copied map[string]any
			raw, _ := json.Marshal(state)
			_ = json.Unmarshal(raw, &copied)
			mutate(copied)
			broken := doc
			broken.State, _ = json.Marshal(copied)
			if err := (scenarioCodec{}).Validate(context.Background(), broken); err == nil {
				t.Fatal("validation passed")
			}
		})
	}
}

// A rep's follow-up after a call: read who is on the deal and what was said,
// log the call, set the next task for the owner, move the deal forward.
func TestFollowupWorkflowReadsAndWritesActivity(t *testing.T) {
	db := openTestDB(t, loadScenario(t, "acme-followups.v1.json"))
	handler := newTestHandler(t, db, &testIDs{})
	call := func(method, path, body string, want int) map[string]any {
		t.Helper()
		response := request(t, handler, method, path, body, testToken)
		if response.Code != want {
			t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(response.Body.Bytes(), &out)
		return out
	}

	deal := call(http.MethodGet, "/crm/v3/objects/deals/303?associations=contacts,companies", "", http.StatusOK)
	associations, _ := json.Marshal(deal["associations"])
	if !strings.Contains(string(associations), `"id":"109","type":"deal_to_contact"`) || !strings.Contains(string(associations), `"208"`) {
		t.Fatalf("deal 303 associations = %s", associations)
	}
	notes := call(http.MethodGet, "/crm/v4/objects/deals/303/associations/notes", "", http.StatusOK)
	if got, _ := json.Marshal(notes); !strings.Contains(string(got), `"toObjectId":"501"`) || !strings.Contains(string(got), `"typeId":213`) {
		t.Fatalf("deal 303 notes = %s", got)
	}
	// The pair reads from either end with the reverse direction's type id.
	fromContact := call(http.MethodGet, "/crm/v4/objects/0-1/109/associations/0-3", "", http.StatusOK)
	if got, _ := json.Marshal(fromContact); !strings.Contains(string(got), `"toObjectId":"303"`) || !strings.Contains(string(got), `"typeId":4`) {
		t.Fatalf("contact 109 deals = %s", got)
	}

	owners := call(http.MethodGet, "/crm/v3/owners?email=riya.kapoor@acme.example", "", http.StatusOK)
	if results := owners["results"].([]any); len(results) != 1 || results[0].(map[string]any)["id"] != "7001" {
		t.Fatalf("owners = %v", owners)
	}
	pipeline := call(http.MethodGet, "/crm/v3/pipelines/deals/default", "", http.StatusOK)
	if stages := pipeline["stages"].([]any); len(stages) != 7 || stages[1].(map[string]any)["id"] != "qualifiedtobuy" {
		t.Fatalf("deal stages = %v", pipeline["stages"])
	}

	note := call(http.MethodPost, "/crm/v3/objects/notes", `{"properties":{"hs_note_body":"Demo went well; Noah wants pricing for 8 seats.","hs_timestamp":"2026-12-01T15:00:00Z","hubspot_owner_id":"7001"},
		"associations":[{"to":{"id":"303"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":214}]}]}`, http.StatusCreated)
	task := call(http.MethodPost, "/crm/v3/objects/tasks", `{"properties":{"hs_task_subject":"Send Helix Bio 8-seat pricing","hs_timestamp":"2026-12-04T17:00:00Z","hubspot_owner_id":"7001"},
		"associations":[{"to":{"id":"303"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":216}]},{"to":{"id":"109"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":204}]}]}`, http.StatusCreated)
	if task["properties"].(map[string]any)["hs_task_status"] != "NOT_STARTED" {
		t.Fatalf("new task status = %v", task["properties"])
	}
	call(http.MethodPatch, "/crm/v3/objects/deals/303", `{"properties":{"dealstage":"qualifiedtobuy"}}`, http.StatusOK)
	call(http.MethodPatch, "/crm/v3/objects/tasks/601", `{"properties":{"hs_task_status":"COMPLETED"}}`, http.StatusOK)

	notes = call(http.MethodGet, "/crm/v4/objects/deals/303/associations/notes", "", http.StatusOK)
	if got, _ := json.Marshal(notes); !strings.Contains(string(got), `"toObjectId":"`+note["id"].(string)+`"`) {
		t.Fatalf("new note not on deal 303: %s", got)
	}
	open := call(http.MethodPost, "/crm/v3/objects/tasks/search", `{"filterGroups":[{"filters":[{"propertyName":"hs_task_status","operator":"EQ","value":"NOT_STARTED"},{"propertyName":"hubspot_owner_id","operator":"EQ","value":"7001"}]}]}`, http.StatusOK)
	if got, _ := json.Marshal(open); !strings.Contains(string(got), task["id"].(string)) || strings.Contains(string(got), `"id":"601"`) {
		t.Fatalf("Riya's open tasks = %s", got)
	}
	contactTasks := call(http.MethodGet, "/crm/v4/objects/contacts/109/associations/tasks", "", http.StatusOK)
	if got, _ := json.Marshal(contactTasks); !strings.Contains(string(got), task["id"].(string)) {
		t.Fatalf("contact 109 tasks = %s", got)
	}

	call(http.MethodPut, "/crm/v4/objects/contacts/108/associations/default/deals/303", "", http.StatusOK)
	contacts := call(http.MethodGet, "/crm/v4/objects/deals/303/associations/contacts", "", http.StatusOK)
	if got, _ := json.Marshal(contacts); !strings.Contains(string(got), `"toObjectId":"108"`) {
		t.Fatalf("deal 303 contacts after association = %s", got)
	}
}

func TestActivityRejectsWhatHubSpotRejects(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-followups.v1.json")), &testIDs{})
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		message                  string
	}{
		{"note without hs_timestamp", http.MethodPost, "/crm/v3/objects/notes", `{"properties":{"hs_note_body":"hi"}}`, 400, "hs_timestamp is required"},
		{"task on a missing deal", http.MethodPost, "/crm/v3/objects/tasks", `{"properties":{"hs_timestamp":"2026-12-04T17:00:00Z"},"associations":[{"to":{"id":"999"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":216}]}]}`, 400, "deal 999 does not exist"},
		{"association type for another object", http.MethodPost, "/crm/v3/objects/notes", `{"properties":{"hs_timestamp":"2026-12-04T17:00:00Z"},"associations":[{"to":{"id":"303"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":3}]}]}`, 400, "not valid for note"},
		{"pipelines of an unknown type", http.MethodGet, "/crm/v3/pipelines/widgets", "", 400, "unknown object type"},
		{"associations of a missing deal", http.MethodGet, "/crm/v4/objects/deals/999/associations/contacts", "", 404, "deal not found"},
		{"missing owner", http.MethodGet, "/crm/v3/owners/4242", "", 404, "owner not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := request(t, handler, tc.method, tc.path, tc.body, testToken)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.message) {
				t.Fatalf("%s %s = %d %s", tc.method, tc.path, response.Code, response.Body.String())
			}
		})
	}
}

func TestTwoHubSpotInstancesKeepActivitySeparate(t *testing.T) {
	doc := loadScenario(t, "acme-followups.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	created := request(t, first, http.MethodPut, "/crm/v4/objects/contacts/108/associations/default/deals/303", "", testToken)
	if created.Code != http.StatusOK {
		t.Fatalf("associate = %d %s", created.Code, created.Body.String())
	}
	other := request(t, second, http.MethodGet, "/crm/v4/objects/deals/303/associations/contacts", "", testToken)
	if other.Code != http.StatusOK || strings.Contains(other.Body.String(), `"108"`) {
		t.Fatalf("second instance saw the association = %d %s", other.Code, other.Body.String())
	}
}
