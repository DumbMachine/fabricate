package hubspot

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

const extScenario = `{
 "$contract":"fabricate.scenario","$contractVersion":1,"$id":"hubspot.ext-test.v1","$resource":"hubspot","$resourceVersion":"v3",
 "state":{
  "contacts":[{"id":"1","properties":{"email":"a@x.example"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"},{"id":"2","properties":{"email":"b@x.example"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"}],
  "companies":[{"id":"10","properties":{"name":"X"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"}],
  "deals":[
   {"id":"20","properties":{"dealname":"D1","amount":"1000","notes_last_contacted":"2026-11-01T00:00:00Z"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"},
   {"id":"21","properties":{"dealname":"D2","amount":"5000","notes_last_contacted":"2026-11-20T00:00:00Z"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"},
   {"id":"22","properties":{"dealname":"D3","amount":"9000"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"}
  ],
  "tickets":[],
  "notes":[{"id":"30","properties":{"hs_note_body":"called","hs_timestamp":"2026-11-02T00:00:00Z"},"createdAt":"2026-08-01T00:00:00Z","updatedAt":"2026-08-01T00:00:00Z"}],
  "associations":[
   {"fromType":"deals","fromId":"20","toType":"companies","toId":"10"},
   {"fromType":"deals","fromId":"20","toType":"contacts","toId":"1"},
   {"fromType":"notes","fromId":"30","toType":"deals","toId":"20"}
  ]}}`

func extDoc(t *testing.T, raw string) scenario.Document {
	t.Helper()
	doc, err := scenario.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func extHandler(t *testing.T) http.Handler {
	t.Helper()
	return newTestHandler(t, openTestDB(t, extDoc(t, extScenario)), &testIDs{})
}

func decode(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return out
}

func TestAssociationsOnRead(t *testing.T) {
	h := extHandler(t)
	res := request(t, h, http.MethodGet, "/crm/v3/objects/deals/20?associations=contacts,companies,notes", "", testToken)
	if res.Code != 200 {
		t.Fatal(res.Body.String())
	}
	assoc := decode(t, res.Body.String())["associations"].(map[string]any)
	contacts := assoc["contacts"].(map[string]any)["results"].([]any)
	if len(contacts) != 1 || contacts[0].(map[string]any)["id"] != "1" || contacts[0].(map[string]any)["type"] != "deal_to_contact" {
		t.Fatalf("contacts assoc = %v", contacts)
	}
	// symmetric: the note was stored note->deal but reads from the deal side.
	if len(assoc["notes"].(map[string]any)["results"].([]any)) != 1 {
		t.Fatalf("notes assoc = %v", assoc["notes"])
	}
	res = request(t, h, http.MethodGet, "/crm/v3/objects/contacts/1?associations=deals", "", testToken)
	if !strings.Contains(res.Body.String(), `"contact_to_deal"`) {
		t.Fatalf("reverse assoc = %s", res.Body.String())
	}
	res = request(t, h, http.MethodGet, "/crm/v3/objects/deals/20", "", testToken)
	if strings.Contains(res.Body.String(), "associations") {
		t.Fatalf("unexpected associations: %s", res.Body.String())
	}
}

func TestEngagementObjectsAndCreateWithAssociations(t *testing.T) {
	h := extHandler(t)
	if r := request(t, h, http.MethodGet, "/crm/v3/objects/notes", "", ""); r.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated notes = %d", r.Code)
	}
	body := `{"properties":{"hs_task_subject":"Send security packet","hs_task_status":"NOT_STARTED","hs_timestamp":"2026-11-27T09:00:00Z"},
		"associations":[{"to":{"id":"21"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":216}]}]}`
	res := request(t, h, http.MethodPost, "/crm/v3/objects/tasks", body, testToken)
	if res.Code != http.StatusCreated {
		t.Fatalf("create task = %d %s", res.Code, res.Body.String())
	}
	id := decode(t, res.Body.String())["id"].(string)
	res = request(t, h, http.MethodGet, "/crm/v3/objects/deals/21?associations=tasks", "", testToken)
	if !strings.Contains(res.Body.String(), id) {
		t.Fatalf("deal does not list task %s: %s", id, res.Body.String())
	}
	res = request(t, h, http.MethodPost, "/crm/v3/objects/tasks/search", `{"filterGroups":[{"filters":[{"propertyName":"hs_task_status","operator":"EQ","value":"NOT_STARTED"}]}]}`, testToken)
	if !strings.Contains(res.Body.String(), `"total":1`) {
		t.Fatalf("task search = %s", res.Body.String())
	}
	res = request(t, h, http.MethodPatch, "/crm/v3/objects/0-27/"+id, `{"properties":{"hs_task_status":"COMPLETED"}}`, testToken)
	if res.Code != 200 || !strings.Contains(res.Body.String(), "COMPLETED") {
		t.Fatalf("patch task = %d %s", res.Code, res.Body.String())
	}
	res = request(t, h, http.MethodPost, "/crm/v3/objects/deals", `{"properties":{"dealname":"New"},"associations":[{"to":{"id":"2"},"types":[{"associationCategory":"HUBSPOT_DEFINED","associationTypeId":3}]}]}`, testToken)
	newID := decode(t, res.Body.String())["id"].(string)
	res = request(t, h, http.MethodGet, "/crm/v3/objects/deals/"+newID+"?associations=contacts", "", testToken)
	if !strings.Contains(res.Body.String(), `"id":"2"`) {
		t.Fatalf("created deal lost contact: %s", res.Body.String())
	}
	if r := request(t, h, http.MethodGet, "/crm/v3/objects/notes/missing", "", testToken); r.Code != 404 {
		t.Fatalf("missing note = %d", r.Code)
	}
}

func TestSearchOperatorsSortsAndPaging(t *testing.T) {
	h := extHandler(t)
	search := func(body string) map[string]any {
		res := request(t, h, http.MethodPost, "/crm/v3/objects/deals/search", body, testToken)
		if res.Code != 200 {
			t.Fatalf("search %s = %d %s", body, res.Code, res.Body.String())
		}
		return decode(t, res.Body.String())
	}
	// 2026-11-12T00:00:00Z == 1794441600000 ms
	for _, v := range []string{"2026-11-12T00:00:00Z", "1794441600000"} {
		out := search(`{"filterGroups":[{"filters":[{"propertyName":"notes_last_contacted","operator":"LT","value":"` + v + `"}]}]}`)
		if out["total"].(float64) != 1 {
			t.Fatalf("LT %s = %v", v, out)
		}
	}
	if out := search(`{"filterGroups":[{"filters":[{"propertyName":"notes_last_contacted","operator":"NOT_HAS_PROPERTY"}]}]}`); out["total"].(float64) != 1 {
		t.Fatalf("NOT_HAS_PROPERTY = %v", out)
	}
	if out := search(`{"filterGroups":[{"filters":[{"propertyName":"amount","operator":"GTE","value":"5000"}]}]}`); out["total"].(float64) != 2 {
		t.Fatalf("numeric GTE = %v", out)
	}
	if out := search(`{"filterGroups":[{"filters":[{"propertyName":"dealname","operator":"IN","values":["D1","D3"]}]}]}`); out["total"].(float64) != 2 {
		t.Fatalf("IN = %v", out)
	}
	out := search(`{"sorts":[{"propertyName":"amount","direction":"DESCENDING"}],"limit":2}`)
	results := out["results"].([]any)
	if len(results) != 2 || results[0].(map[string]any)["id"] != "22" {
		t.Fatalf("sorted page = %v", out)
	}
	next := out["paging"].(map[string]any)["next"].(map[string]any)["after"].(string)
	out = search(`{"sorts":["-amount"],"limit":2,"after":"` + next + `"}`)
	if len(out["results"].([]any)) != 1 || out["results"].([]any)[0].(map[string]any)["id"] != "20" || out["paging"] != nil {
		t.Fatalf("second page = %v", out)
	}
	if out := search(`{"filterGroups":[{"filters":[{"propertyName":"hs_object_id","operator":"EQ","value":"21"}]}]}`); out["total"].(float64) != 1 {
		t.Fatalf("hs_object_id = %v", out)
	}
}

func TestListPagingDefaultsToTen(t *testing.T) {
	h := extHandler(t)
	for i := 0; i < 12; i++ {
		request(t, h, http.MethodPost, "/crm/v3/objects/contacts", `{"properties":{"email":"n@x.example"}}`, testToken)
	}
	out := decode(t, request(t, h, http.MethodGet, "/crm/v3/objects/contacts", "", testToken).Body.String())
	if len(out["results"].([]any)) != 10 || out["paging"] == nil {
		t.Fatalf("first page = %d paging=%v", len(out["results"].([]any)), out["paging"])
	}
	res := request(t, h, http.MethodGet, "/crm/v3/objects/contacts?limit=100&after=10", "", testToken)
	if got := len(decode(t, res.Body.String())["results"].([]any)); got != 4 {
		t.Fatalf("tail page = %d", got)
	}
}

func TestV4AssociationsAndBatch(t *testing.T) {
	h := extHandler(t)
	res := request(t, h, http.MethodGet, "/crm/v4/objects/deals/20/associations/contacts", "", testToken)
	results := decode(t, res.Body.String())["results"].([]any)
	if res.Code != 200 || len(results) != 1 || results[0].(map[string]any)["toObjectId"].(float64) != 1 {
		t.Fatalf("v4 read = %d %s", res.Code, res.Body.String())
	}
	if r := request(t, h, http.MethodPut, "/crm/v4/objects/deals/21/associations/default/contacts/2", "", testToken); r.Code != 200 {
		t.Fatalf("v4 put = %d %s", r.Code, r.Body.String())
	}
	res = request(t, h, http.MethodPost, "/crm/v4/associations/deals/contacts/batch/read", `{"inputs":[{"id":"21"},{"id":"22"}]}`, testToken)
	if !strings.Contains(res.Body.String(), `"toObjectId":2`) {
		t.Fatalf("v4 batch read = %s", res.Body.String())
	}
	if r := request(t, h, http.MethodDelete, "/crm/v4/objects/deals/21/associations/contacts/2", "", testToken); r.Code != 204 {
		t.Fatalf("v4 delete = %d", r.Code)
	}
	res = request(t, h, http.MethodGet, "/crm/v4/objects/deals/21/associations/contacts", "", testToken)
	if got := len(decode(t, res.Body.String())["results"].([]any)); got != 0 {
		t.Fatalf("after delete = %d", got)
	}
	if r := request(t, h, http.MethodGet, "/crm/v4/objects/widgets/1/associations/contacts", "", testToken); r.Code != 404 {
		t.Fatalf("unknown type = %d", r.Code)
	}
	if r := request(t, h, http.MethodGet, "/crm/v4/objects/deals/20/associations/contacts", "", ""); r.Code != 401 {
		t.Fatalf("unauth v4 = %d", r.Code)
	}
	res = request(t, h, http.MethodPost, "/crm/v3/objects/deals/batch/read", `{"inputs":[{"id":"20"},{"id":"22"},{"id":"nope"}],"properties":["dealname"]}`, testToken)
	if !strings.Contains(res.Body.String(), `"D1"`) || strings.Count(res.Body.String(), `"dealname"`) != 2 {
		t.Fatalf("batch read = %s", res.Body.String())
	}
	res = request(t, h, http.MethodPost, "/crm/v3/objects/notes/batch/create", `{"inputs":[{"properties":{"hs_note_body":"x"}}]}`, testToken)
	if res.Code != 201 {
		t.Fatalf("batch create = %d %s", res.Code, res.Body.String())
	}
}

func TestExtScenarioRoundTripsAndRejectsDanglingAssociation(t *testing.T) {
	parsed := extDoc(t, extScenario)
	db := openTestDB(t, parsed)
	dumped, err := scenarioCodec{}.Dump(t.Context(), db, parsed.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(parsed)
	after, _ := scenario.CanonicalJSON(dumped)
	if string(before) != string(after) {
		t.Fatalf("round trip changed:\n%s\n%s", before, after)
	}
	bad := extDoc(t, strings.Replace(extScenario, `"toId":"10"`, `"toId":"999"`, 1))
	if err := (scenarioCodec{}).Validate(t.Context(), bad); err == nil {
		t.Fatal("dangling association accepted")
	}
}

func TestNextDimPipelineScenario(t *testing.T) {
	doc := loadScenario(t, "nextdim-pipeline.v1.json")
	codec := scenarioCodec{}
	if err := codec.Validate(t.Context(), doc); err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t, doc)
	dumped, err := codec.Dump(t.Context(), db, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(doc)
	after, _ := scenario.CanonicalJSON(dumped)
	if string(before) != string(after) {
		t.Fatal("load/dump changed the baseline")
	}
	h := newTestHandler(t, db, &testIDs{})
	search := func(objectType, body string) map[string]any {
		res := request(t, h, http.MethodPost, "/crm/v3/objects/"+objectType+"/search", body, testToken)
		if res.Code != 200 {
			t.Fatalf("%s search = %d %s", objectType, res.Code, res.Body.String())
		}
		return decode(t, res.Body.String())
	}
	total := func(m map[string]any) int { return int(m["total"].(float64)) }
	if n := total(search("companies", `{"limit":1}`)); n != 45 {
		t.Fatalf("companies = %d", n)
	}
	if n := total(search("deals", `{"limit":1}`)); n != 55 {
		t.Fatalf("deals = %d", n)
	}
	if n := total(search("deals", `{"filterGroups":[{"filters":[{"propertyName":"dealstage","operator":"EQ","value":"closedwon"}]}]}`)); n != 12 {
		t.Fatalf("closed won = %d", n)
	}
	if n := total(search("deals", `{"filterGroups":[{"filters":[{"propertyName":"dealstage","operator":"EQ","value":"closedlost"},{"propertyName":"closed_lost_reason","operator":"HAS_PROPERTY"}]}]}`)); n != 13 {
		t.Fatalf("closed lost with reason = %d", n)
	}
	open := `{"propertyName":"hs_is_closed","operator":"EQ","value":"false"}`
	// planted problems (world date 2026-11-26)
	if n := total(search("deals", `{"filterGroups":[{"filters":[`+open+`,{"propertyName":"notes_last_contacted","operator":"LT","value":"2026-11-12T00:00:00Z"}]}]}`)); n != 8 {
		t.Fatalf("stale deals = %d, want 8", n)
	}
	if n := total(search("deals", `{"filterGroups":[{"filters":[`+open+`,{"propertyName":"closedate","operator":"LT","value":"2026-11-26T00:00:00Z"}]}]}`)); n != 3 {
		t.Fatalf("past-due deals = %d, want 3", n)
	}
	if n := total(search("deals", `{"filterGroups":[{"filters":[`+open+`,{"propertyName":"hs_next_step","operator":"NOT_HAS_PROPERTY"}]}]}`)); n != 2 {
		t.Fatalf("deals without next step = %d, want 2", n)
	}
	if n := total(search("deals", `{"filterGroups":[{"filters":[`+open+`,{"propertyName":"pilot_end_date","operator":"BETWEEN","value":"2026-11-30T00:00:00Z","highValue":"2026-12-05T00:00:00Z"}]}]}`)); n != 2 {
		t.Fatalf("pilots ending next week = %d, want 2", n)
	}
	// every deal is associated with a company and a contact.
	res := request(t, h, http.MethodGet, "/crm/v3/objects/deals?limit=100&associations=companies,contacts", "", testToken)
	for _, raw := range decode(t, res.Body.String())["results"].([]any) {
		deal := raw.(map[string]any)
		assoc, _ := deal["associations"].(map[string]any)
		if assoc["companies"] == nil || assoc["contacts"] == nil {
			t.Fatalf("deal %v lacks company or contact association", deal["id"])
		}
	}
	// notes and meetings exist and hang off deals.
	for _, kind := range []string{"notes", "tasks", "meetings", "calls", "emails"} {
		if n := total(search(kind, `{"limit":1}`)); n == 0 {
			t.Fatalf("no %s in scenario", kind)
		}
	}
}
