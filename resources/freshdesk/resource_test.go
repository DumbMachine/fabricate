package freshdesk

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/freshdesk/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_freshdesk_test_token"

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "freshdesk.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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

func newTestHandler(t *testing.T, db *sql.DB, ids *testIDs) http.Handler {
	t.Helper()
	resource := NewResource()
	server, err := resource.NewServer(context.Background(), httpresource.ServerDependencies{
		DB: db, Clock: httpresource.FixedClock{Time: time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)},
		IDs: ids, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	return httpresource.UnimplementedMiddleware(resource.Descriptor(), server.Handler())
}

func request(t *testing.T, handler http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func do(t *testing.T, handler http.Handler, method, path, body string) (int, any) {
	t.Helper()
	recorder := request(t, handler, method, path, body, testToken)
	var out any
	if recorder.Body.Len() > 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, recorder.Body.String(), err)
		}
	}
	return recorder.Code, out
}

func ids(t *testing.T, list any) string {
	t.Helper()
	items, ok := list.([]any)
	if !ok {
		t.Fatalf("expected a list, got %v", list)
	}
	var out []string
	for _, item := range items {
		out = append(out, fmt.Sprint(item.(map[string]any)["id"]))
	}
	return strings.Join(out, ",")
}

func search(path, q string) string { return path + "?query=" + url.QueryEscape(q) }

func TestScenariosValidateAndRoundTrip(t *testing.T) {
	for _, name := range []string{"minimal.v1.json", "acme-desk.v1.json"} {
		doc := loadScenario(t, name)
		codec := scenarioCodec{}
		if err := codec.Validate(context.Background(), doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		dumped, err := codec.Dump(context.Background(), openTestDB(t, doc), doc.Metadata())
		if err != nil {
			t.Fatal(err)
		}
		before, _ := scenario.CanonicalJSON(doc)
		after, _ := scenario.CanonicalJSON(dumped)
		if string(before) != string(after) {
			t.Fatalf("%s: load/dump changed the baseline:\nbefore=%s\nafter=%s", name, before, after)
		}
	}
}

func TestCompiledOpenAPIContract(t *testing.T) {
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, item := range spec.Paths.Map() {
		count += len(item.Operations())
	}
	if count != 22 {
		t.Fatalf("compiled operation count = %d, want 22", count)
	}
	resource := NewResource()
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestAuthListsAndSearch(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-desk.v1.json")), &testIDs{})
	req := httptest.NewRequest(http.MethodGet, "/api/v2/agents/me", nil)
	req.SetBasicAuth(testToken, "X")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), "val@acme.example") {
		t.Fatalf("api key basic auth = %d %s", recorder.Code, recorder.Body.String())
	}
	if code := request(t, handler, http.MethodGet, "/api/v2/agents/me", "", "wrong").Code; code != 401 {
		t.Fatalf("wrong key = %d", code)
	}
	_, list := do(t, handler, http.MethodGet, "/api/v2/tickets", "")
	if ids(t, list) != "2,1,3" {
		t.Fatalf("default list (created in 30 days, newest first) = %v", ids(t, list))
	}
	_, list = do(t, handler, http.MethodGet, "/api/v2/tickets?updated_since=2026-11-20T00:00:00Z", "")
	if ids(t, list) != "2,1" {
		t.Fatalf("updated_since = %v", ids(t, list))
	}
	_, list = do(t, handler, http.MethodGet, "/api/v2/tickets?email=ben@laketech.example&include=requester", "")
	first := list.([]any)[0].(map[string]any)
	if ids(t, list) != "2,3" || first["requester"].(map[string]any)["email"] != "ben@laketech.example" {
		t.Fatalf("by requester email = %v", list)
	}
	cases := []struct{ q, want string }{
		{`"status:2"`, "2,1"},
		{`"status:2 AND tag:'refund'"`, "1"},
		// Freshdesk's > and < include the bound: priority:>3 is 3 or higher.
		{`"priority:>3 OR type:'Question'"`, "2,1,3"},
		{`"priority:>4"`, "2"},
		{`"(status:2 OR status:5) AND agent_id:null"`, "2"},
		{`"cf_plan:'Enterprise'"`, "1"},
		{`"created_at:>'2026-11-20'"`, "2,1"},
	}
	for _, tc := range cases {
		code, body := do(t, handler, http.MethodGet, search("/api/v2/search/tickets", tc.q), "")
		if code != 200 {
			t.Fatalf("%s = %d %v", tc.q, code, body)
		}
		if got := ids(t, body.(map[string]any)["results"]); got != tc.want {
			t.Errorf("%s = %s, want %s", tc.q, got, tc.want)
		}
	}
	for _, bad := range []string{`status:2`, `"subject:'refund'"`, `"status:open"`} {
		if code, _ := do(t, handler, http.MethodGet, search("/api/v2/search/tickets", bad), ""); code != 400 {
			t.Errorf("%s = %d, want 400", bad, code)
		}
	}
	_, contacts := do(t, handler, http.MethodGet, search("/api/v2/search/contacts", `"email:'dana@northwind.example'"`), "")
	if ids(t, contacts.(map[string]any)["results"]) != "41" {
		t.Fatalf("contact search = %v", contacts)
	}
	_, articles := do(t, handler, http.MethodGet, "/api/v2/search/solutions?term=refunds", "")
	if ids(t, articles) != "72,71" && ids(t, articles) != "71,72" {
		t.Fatalf("solution search (drafts excluded, agent folders included) = %v", articles)
	}
	_, canned := do(t, handler, http.MethodGet, "/api/v2/canned_response_folders/81/responses", "")
	if ids(t, canned) != "91" {
		t.Fatalf("canned = %v", canned)
	}
	if recorder := request(t, handler, http.MethodGet, "/api/v2/surveys", "", testToken); recorder.Code != 404 {
		t.Fatalf("unimplemented = %d", recorder.Code)
	}
}

func TestTicketLifecycle(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-desk.v1.json")), &testIDs{})
	code, created := do(t, handler, http.MethodPost, "/api/v2/tickets", `{"subject":"Card declined abroad","description":"<div>Declined in Lisbon.</div>","email":"rui@costa.example","status":2,"priority":3,"source":1}`)
	ticket := created.(map[string]any)
	if code != 201 || ticket["id"].(float64) != 4 {
		t.Fatalf("create = %d %v", code, created)
	}
	if code, body := do(t, handler, http.MethodPost, "/api/v2/tickets", `{"subject":"x","description":"y","email":"a@b.example"}`); code != 400 || !strings.Contains(fmt.Sprint(body), "missing_field") {
		t.Fatalf("missing status = %d %v", code, body)
	}
	code, reply := do(t, handler, http.MethodPost, "/api/v2/tickets/4/reply", `{"body":"<p>We added a travel notice.</p>"}`)
	if code != 201 || reply.(map[string]any)["to_emails"].([]any)[0] != "rui@costa.example" {
		t.Fatalf("reply = %d %v", code, reply)
	}
	_, note := do(t, handler, http.MethodPost, "/api/v2/tickets/4/notes", `{"body":"Checked the processor."}`)
	if note.(map[string]any)["private"] != true {
		t.Fatalf("note defaults to private: %v", note)
	}
	_, conv := do(t, handler, http.MethodGet, "/api/v2/tickets/4/conversations", "")
	if len(conv.([]any)) != 2 {
		t.Fatalf("conversations = %v", conv)
	}
	code, updated := do(t, handler, http.MethodPut, "/api/v2/tickets/4", `{"status":4,"responder_id":12,"tags":["travel"],"custom_fields":{"cf_plan":"Plus"}}`)
	if code != 200 || updated.(map[string]any)["status"].(float64) != 4 {
		t.Fatalf("update = %d %v", code, updated)
	}
	if code, _ := do(t, handler, http.MethodPut, "/api/v2/tickets/4", `{"status":9}`); code != 400 {
		t.Fatalf("invalid status = %d", code)
	}
	if code, _ := do(t, handler, http.MethodPut, "/api/v2/tickets/4", `{"responder_id":999}`); code != 400 {
		t.Fatalf("unknown agent = %d", code)
	}
	if code, _ := do(t, handler, http.MethodGet, "/api/v2/tickets/404", ""); code != 404 {
		t.Fatalf("missing ticket = %d", code)
	}
	_, full := do(t, handler, http.MethodGet, "/api/v2/tickets/1?include=conversations", "")
	if len(full.(map[string]any)["conversations"].([]any)) != 1 {
		t.Fatalf("include conversations = %v", full)
	}
}

func TestTwoFreshdeskInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, "acme-desk.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	do(t, first, http.MethodPost, "/api/v2/tickets/1/reply", `{"body":"Refund approved."}`)
	_, conv := do(t, second, http.MethodGet, "/api/v2/tickets/1/conversations", "")
	if len(conv.([]any)) != 1 {
		t.Fatalf("second instance leaked state: %v", conv)
	}
}
