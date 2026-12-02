package intercom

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
	"github.com/dumbmachine/fabricate/resources/intercom/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_intercom_test_token"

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "intercom.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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
		DB: db, Clock: httpresource.FixedClock{Time: time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)},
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


func do(t *testing.T, handler http.Handler, method, path, body string) (int, map[string]any) {
	t.Helper()
	recorder := request(t, handler, method, path, body, testToken)
	var out map[string]any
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

func TestScenariosValidateAndRoundTrip(t *testing.T) {
	for _, name := range []string{"minimal.v1.json", "acme-inbox.v1.json"} {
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
	if count != 23 {
		t.Fatalf("compiled operation count = %d, want 23", count)
	}
	resource := NewResource()
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestReadsAndSearch(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-inbox.v1.json")), &testIDs{})
	if code := request(t, handler, http.MethodGet, "/me", "", "").Code; code != http.StatusUnauthorized {
		t.Fatalf("anonymous = %d", code)
	}
	_, me := do(t, handler, http.MethodGet, "/me", "")
	if me["email"] != "val@acme.example" || me["app"] == nil {
		t.Fatalf("me = %v", me)
	}
	_, page := do(t, handler, http.MethodGet, "/contacts?per_page=4", "")
	next := page["pages"].(map[string]any)["next"].(map[string]any)["starting_after"].(string)
	_, page2 := do(t, handler, http.MethodGet, "/contacts?per_page=4&starting_after="+next, "")
	if len(page["data"].([]any)) != 4 || len(page2["data"].([]any)) != 2 || page["total_count"].(float64) != 6 {
		t.Fatalf("cursor pages = %v / %v", page, page2)
	}
	_, found := do(t, handler, http.MethodPost, "/contacts/search", `{"query":{"field":"email","operator":"$","value":"northwind.example"}}`)
	if ids(t, found["data"]) != "contact-dana" {
		t.Fatalf("contact search = %v", found)
	}
	cases := []struct{ query, want string }{
		{`{"field":"source.body","operator":"~","value":"INV-4812"}`, "101"},
		{`{"operator":"AND","value":[{"field":"state","operator":"=","value":"open"},{"field":"tag_ids","operator":"IN","value":["9001"]}]}`, "101"},
		{`{"field":"source.author.email","operator":"=","value":"amina@qitaf.example"}`, "105"},
	}
	for _, tc := range cases {
		code, body := do(t, handler, http.MethodPost, "/conversations/search", `{"query":`+tc.query+`}`)
		if code != 200 || ids(t, body["conversations"]) != tc.want {
			t.Errorf("search %s = %d %v, want %s", tc.query, code, body, tc.want)
		}
	}
	if code, _ := do(t, handler, http.MethodPost, "/conversations/search", `{"query":{"field":"state","operator":"LIKE","value":"x"}}`); code != 400 {
		t.Fatalf("unsupported operator = %d", code)
	}
	_, conv := do(t, handler, http.MethodGet, "/conversations/105", "")
	if conv["source"].(map[string]any)["author"].(map[string]any)["email"] != "amina@qitaf.example" || conv["conversation_parts"] == nil {
		t.Fatalf("conversation = %v", conv)
	}
	_, articles := do(t, handler, http.MethodGet, "/articles/search?phrase=refunds&state=published", "")
	if ids(t, articles["data"].(map[string]any)["articles"]) != "501" {
		t.Fatalf("article search = %v", articles)
	}
	_, internal := do(t, handler, http.MethodGet, "/internal_articles/701", "")
	if !strings.Contains(fmt.Sprint(internal["body"]), "Harper's approval") {
		t.Fatalf("internal article = %v", internal)
	}
	_, teams := do(t, handler, http.MethodGet, "/teams", "")
	if teams["type"] != "team.list" {
		t.Fatalf("teams = %v", teams)
	}
	recorder := request(t, handler, http.MethodGet, "/data_exports", "", testToken)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unimplemented = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestConversationLifecycle(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-inbox.v1.json")), &testIDs{})
	code, msg := do(t, handler, http.MethodPost, "/conversations", `{"from":{"type":"user","id":"contact-ben"},"body":"My webhook stopped firing after the rotation."}`)
	if code != 200 || msg["type"] != "user_message" {
		t.Fatalf("create = %d %v", code, msg)
	}
	id := msg["conversation_id"].(string)
	if code, _ := do(t, handler, http.MethodPost, "/conversations/"+id+"/reply", `{"message_type":"comment","type":"admin","admin_id":"nobody","body":"hi"}`); code != 400 {
		t.Fatalf("unknown admin = %d", code)
	}
	_, conv := do(t, handler, http.MethodPost, "/conversations/"+id+"/reply", `{"message_type":"note","type":"admin","admin_id":"admin-val","body":"Checked the logs."}`)
	_, conv = do(t, handler, http.MethodPost, "/conversations/"+id+"/reply", `{"message_type":"comment","type":"admin","admin_id":"admin-val","body":"Re-register the endpoint and it will resume."}`)
	parts := conv["conversation_parts"].(map[string]any)["conversation_parts"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["part_type"] != "note" || parts[1].(map[string]any)["part_type"] != "comment" {
		t.Fatalf("parts = %v", parts)
	}
	_, conv = do(t, handler, http.MethodPost, "/conversations/"+id+"/parts", `{"message_type":"assignment","type":"admin","admin_id":"admin-val","assignee_id":"admin-harper"}`)
	if conv["admin_assignee_id"] != "admin-harper" {
		t.Fatalf("assign = %v", conv["admin_assignee_id"])
	}
	_, conv = do(t, handler, http.MethodPost, "/conversations/"+id+"/parts", `{"message_type":"close","type":"admin","admin_id":"admin-val"}`)
	if conv["state"] != "closed" || conv["open"] != false {
		t.Fatalf("close = %v", conv)
	}
	_, tagged := do(t, handler, http.MethodPost, "/conversations/"+id+"/tags", `{"id":"9002","admin_id":"admin-val"}`)
	if tagged["name"] != "vip" {
		t.Fatalf("tag = %v", tagged)
	}
	_, found := do(t, handler, http.MethodPost, "/conversations/search", `{"query":{"field":"tag_ids","operator":"=","value":"9002"}}`)
	if ids(t, found["conversations"]) != id {
		t.Fatalf("tagged search = %v", found)
	}
	if code, _ := do(t, handler, http.MethodGet, "/conversations/999", ""); code != 404 {
		t.Fatalf("missing conversation = %d", code)
	}
}

func TestTwoIntercomInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, "acme-inbox.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	do(t, first, http.MethodPost, "/conversations/101/reply", `{"message_type":"comment","type":"admin","admin_id":"admin-val","body":"Refund issued."}`)
	_, conv := do(t, second, http.MethodGet, "/conversations/101", "")
	if strings.Contains(fmt.Sprint(conv), "Refund issued") {
		t.Fatalf("second instance leaked state")
	}
}
