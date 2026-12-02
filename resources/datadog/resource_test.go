package datadog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/datadog/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const (
	testToken = "fab_datadog_test_token"
	incident  = "acme-checkout-incident.v1.json"
)

var anchor = time.Date(2026, 12, 1, 14, 45, 0, 0, time.UTC)

type testSecrets map[string]string

func (s testSecrets) Get(_ context.Context, key string) (string, error) {
	value, ok := s[key]
	if !ok {
		return "", fmt.Errorf("missing secret %s", key)
	}
	return value, nil
}

type testIDs struct {
	mu     sync.Mutex
	counts map[string]int
}

func (ids *testIDs) Next(_ context.Context, kind string) (string, error) {
	ids.mu.Lock()
	defer ids.mu.Unlock()
	if ids.counts == nil {
		ids.counts = map[string]int{}
	}
	ids.counts[kind]++
	return fmt.Sprintf("%s-%04d", kind, ids.counts[kind]), nil
}

func loadScenario(t *testing.T, name string) scenario.Document {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("scenarios", name))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := scenario.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func openTestDB(t *testing.T, doc scenario.Document) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "datadog.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	codec := scenarioCodec{}
	if err := codec.Initialize(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := codec.Load(context.Background(), db, doc); err != nil {
		t.Fatal(err)
	}
	return db
}

func newTestHandler(t *testing.T, db *sql.DB, now time.Time) http.Handler {
	t.Helper()
	server, err := NewResource().NewServer(context.Background(), httpresource.ServerDependencies{
		DB: db, Clock: httpresource.FixedClock{Time: now}, IDs: &testIDs{}, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	return server.Handler()
}

func call(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("DD-API-KEY", testToken)
	req.Header.Set("DD-APPLICATION-KEY", testToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func expect(t *testing.T, response *httptest.ResponseRecorder, status int, contains ...string) string {
	t.Helper()
	body := response.Body.String()
	if response.Code != status {
		t.Fatalf("status = %d, want %d: %s", response.Code, status, body)
	}
	for _, want := range contains {
		if !strings.Contains(body, want) {
			t.Fatalf("response lacks %q: %s", want, body)
		}
	}
	return body
}

func TestScenariosValidateAndRoundTrip(t *testing.T) {
	for _, name := range []string{"minimal.v1.json", incident} {
		t.Run(name, func(t *testing.T) {
			doc := loadScenario(t, name)
			dumped, err := (scenarioCodec{}).Dump(context.Background(), openTestDB(t, doc), doc.Metadata())
			if err != nil {
				t.Fatal(err)
			}
			before, _ := scenario.CanonicalJSON(doc)
			after, _ := scenario.CanonicalJSON(dumped)
			if string(before) != string(after) {
				t.Fatalf("load/dump changed the baseline:\nbefore=%s\nafter=%s", before, after)
			}
		})
	}
}

func TestScenarioRejectsADowntimeForAMissingMonitor(t *testing.T) {
	doc := loadScenario(t, incident)
	var state map[string]any
	_ = json.Unmarshal(doc.State, &state)
	state["downtimes"] = []any{map[string]any{"id": "dt1", "scope": "env:prod", "monitor_identifier": map[string]any{"monitor_id": 1}}}
	doc.State, _ = json.Marshal(state)
	if err := (scenarioCodec{}).Validate(context.Background(), doc); err == nil || !strings.Contains(err.Error(), "missing monitor") {
		t.Fatalf("validate = %v", err)
	}
}

func TestCompiledContract(t *testing.T) {
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, item := range spec.Paths.Map() {
		count += len(item.Operations())
	}
	if count != 10 {
		t.Fatalf("compiled operations = %d, want 10", count)
	}
	resource := NewResource()
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestKeysAreRequired(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, incident)), anchor)
	for name, headers := range map[string]map[string]string{
		"no keys":       {},
		"api key only":  {"DD-API-KEY": testToken},
		"wrong api key": {"DD-API-KEY": "nope", "DD-APPLICATION-KEY": testToken},
		"wrong bearer":  {"Authorization": "Bearer nope"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/monitor", nil)
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d", name, recorder.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/monitor", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK {
		t.Fatalf("proxy bearer token: status = %d %s", recorder.Code, recorder.Body.String())
	}
}

// On call: what is alerting, what the logs say, what changed, then open an
// incident, silence the known-noisy monitor, and resolve.
func TestOnCallTriage(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, incident)), anchor)
	triage(t, handler, anchor)
}

// A week later the scenario's times follow the clock, so "the last 30
// minutes" still finds the incident.
func TestLiveAnchorShiftsTheScenarioToNow(t *testing.T) {
	later := time.Date(2027, 3, 10, 9, 0, 0, 0, time.UTC)
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, incident)), later)
	monitor := expect(t, call(t, handler, http.MethodGet, "/api/v1/monitor/4100231", ""), http.StatusOK)
	if !strings.Contains(monitor, `"overall_state_modified":"2027-03-10T08:55:00Z"`) {
		t.Fatalf("monitor time was not shifted: %s", monitor)
	}
	triage(t, handler, later)
}

func triage(t *testing.T, handler http.Handler, now time.Time) {
	t.Helper()
	alerting := expect(t, call(t, handler, http.MethodGet, "/api/v1/monitor?monitor_tags=service:checkout-api", ""), http.StatusOK, "4100231", "4100232")
	if strings.Contains(alerting, "4100250") {
		t.Fatalf("monitor_tags did not filter: %s", alerting)
	}

	errorsBody := expect(t, call(t, handler, http.MethodPost, "/api/v2/logs/events/search",
		`{"filter":{"query":"service:checkout-api status:error @http.status_code:504","from":"now-30m","to":"now"},"page":{"limit":5}}`), http.StatusOK, "Timeout calling tax-service")
	var page struct {
		Data []struct {
			Attributes struct{ Timestamp string } `json:"attributes"`
		} `json:"data"`
		Meta struct {
			Page struct{ After string } `json:"page"`
		} `json:"meta"`
	}
	_ = json.Unmarshal([]byte(errorsBody), &page)
	if len(page.Data) != 5 || page.Meta.Page.After == "" {
		t.Fatalf("first page = %s", errorsBody)
	}
	if page.Data[0].Attributes.Timestamp < page.Data[4].Attributes.Timestamp {
		t.Fatalf("logs are not newest first: %s", errorsBody)
	}
	expect(t, call(t, handler, http.MethodPost, "/api/v2/logs/events/search",
		`{"filter":{"query":"service:checkout-api status:error","from":"now-30m"},"page":{"limit":5,"cursor":"`+page.Meta.Page.After+`"}}`), http.StatusOK, `"data":[{`)
	expect(t, call(t, handler, http.MethodGet, "/api/v2/logs/events?filter%5Bquery%5D=service%3Atax-service+%22pool+exhausted%22&filter%5Bfrom%5D="+
		now.Add(-30*time.Minute).Format(time.RFC3339)+"&filter%5Bto%5D="+now.Format(time.RFC3339)+"&page%5Blimit%5D=10", ""), http.StatusOK, "waiting=188")
	quiet := expect(t, call(t, handler, http.MethodPost, "/api/v2/logs/events/search",
		`{"filter":{"query":"service:checkout-api -status:info -status:error","from":"now-30m"}}`), http.StatusOK)
	if strings.Contains(quiet, "Timeout") || strings.Contains(quiet, "Starting") {
		t.Fatalf("negation did not filter: %s", quiet)
	}

	events := expect(t, call(t, handler, http.MethodGet, fmt.Sprintf("/api/v1/events?start=%d&end=%d&sources=github,launchdarkly", now.Add(-time.Hour).Unix(), now.Unix()), ""),
		http.StatusOK, "v2026.12.01-3", "new-tax-engine")
	if strings.Contains(events, "[Triggered]") || strings.Contains(events, "web v2026.11.30-1") {
		t.Fatalf("events were not filtered: %s", events)
	}

	created := expect(t, call(t, handler, http.MethodPost, "/api/v2/incidents",
		`{"data":{"type":"incidents","attributes":{"title":"Checkout 504s after tax engine rollout","customer_impacted":true,"customer_impact_scope":"~12% of checkouts fail with 504","fields":{"severity":{"type":"dropdown","value":"SEV-2"}}}}}`),
		http.StatusCreated, `"public_id":42`, `"value":"SEV-2"`, `"value":"active"`)
	var out struct {
		Data struct{ ID string } `json:"data"`
	}
	_ = json.Unmarshal([]byte(created), &out)

	downtime := expect(t, call(t, handler, http.MethodPost, "/api/v2/downtime",
		`{"data":{"type":"downtime","attributes":{"scope":"env:prod","monitor_identifier":{"monitor_id":4100260},"schedule":{"end":"now+2d"},"message":"Silenced until the db-replica-2 volume resize."}}}`),
		http.StatusOK, `"status":"active"`)
	_ = downtime
	expect(t, call(t, handler, http.MethodGet, "/api/v1/monitor/4100260?with_downtimes=true", ""), http.StatusOK, `"matching_downtimes":[{`, `"active":true`)

	expect(t, call(t, handler, http.MethodPatch, "/api/v2/incidents/"+out.Data.ID,
		`{"data":{"type":"incidents","attributes":{"fields":{"state":{"type":"dropdown","value":"resolved"}}}}}`), http.StatusOK, `"value":"resolved"`, `"resolved":"`+now.Format(time.RFC3339)+`"`)
	list := expect(t, call(t, handler, http.MethodGet, "/api/v2/incidents", ""), http.StatusOK)
	if strings.Index(list, "Checkout 504s") > strings.Index(list, "Delayed webhook") {
		t.Fatalf("incidents are not newest first: %s", list)
	}
}

func TestRejectsWhatDatadogRejects(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, incident)), anchor)
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		message                  string
	}{
		{"incident without customer_impacted", http.MethodPost, "/api/v2/incidents", `{"data":{"type":"incidents","attributes":{"title":"x"}}}`, 400, "customer_impacted"},
		{"incident with an unknown severity", http.MethodPost, "/api/v2/incidents", `{"data":{"type":"incidents","attributes":{"title":"x","customer_impacted":false,"fields":{"severity":{"value":"SEV-9"}}}}}`, 400, "SEV-1"},
		{"incident of the wrong type", http.MethodPost, "/api/v2/incidents", `{"data":{"type":"incident","attributes":{"title":"x","customer_impacted":false}}}`, 400, "data.type"},
		{"downtime for a missing monitor", http.MethodPost, "/api/v2/downtime", `{"data":{"type":"downtime","attributes":{"scope":"env:prod","monitor_identifier":{"monitor_id":1}}}}`, 400, "not found"},
		{"downtime that ends before it starts", http.MethodPost, "/api/v2/downtime", `{"data":{"type":"downtime","attributes":{"scope":"env:prod","monitor_identifier":{"monitor_id":4100260},"schedule":{"end":"now-1h"}}}}`, 400, "after"},
		{"logs with a bad time", http.MethodPost, "/api/v2/logs/events/search", `{"filter":{"query":"*","from":"yesterday"}}`, 400, "invalid time"},
		{"missing monitor", http.MethodGet, "/api/v1/monitor/1", "", 404, "Monitor not found"},
		{"missing incident", http.MethodGet, "/api/v2/incidents/nope", "", 404, "Incident not found"},
		{"events without a range", http.MethodGet, "/api/v1/events", "", 400, "start"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expect(t, call(t, handler, tc.method, tc.path, tc.body), tc.status, tc.message)
		})
	}
}

func TestTwoDatadogInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, incident)
	first := newTestHandler(t, openTestDB(t, doc), anchor)
	second := newTestHandler(t, openTestDB(t, doc), anchor)
	expect(t, call(t, first, http.MethodPost, "/api/v2/incidents", `{"data":{"type":"incidents","attributes":{"title":"Only here","customer_impacted":false}}}`), http.StatusCreated)
	if list := expect(t, call(t, second, http.MethodGet, "/api/v2/incidents", ""), http.StatusOK); strings.Contains(list, "Only here") {
		t.Fatalf("second instance saw the incident: %s", list)
	}
}
