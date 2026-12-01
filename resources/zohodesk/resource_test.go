package zohodesk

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
	"github.com/dumbmachine/fabricate/resources/zohodesk/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const (
	testToken = "fab_zohodesk_test_token"
	testOrg   = "60001000000"
)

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "zohodesk.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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
		DB: db, Clock: httpresource.FixedClock{Time: time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)},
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
		req.Header.Set("Authorization", "Zoho-oauthtoken "+token)
	}
	req.Header.Set("orgId", testOrg)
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

func field(t *testing.T, list any, key string) string {
	t.Helper()
	t.Helper()
	items, ok := list.([]any)
	if !ok {
		t.Fatalf("expected a data list, got %v", list)
	}
	var out []string
	for _, item := range items {
		out = append(out, fmt.Sprint(item.(map[string]any)[key]))
	}
	return strings.Join(out, ",")
}

func TestScenariosValidateAndRoundTrip(t *testing.T) {
	for _, name := range []string{"minimal.v1.json", "acme-desk.v1.json"} {
		doc := loadScenario(t, name)
		codec := scenarioCodec{}
		if err := codec.Validate(context.Background(), doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		db := openTestDB(t, doc)
		dumped, err := codec.Dump(context.Background(), db, doc.Metadata())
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

func TestScenarioRejectsUnknownAuthor(t *testing.T) {
	doc := loadScenario(t, "acme-desk.v1.json")
	var state map[string]any
	_ = json.Unmarshal(doc.State, &state)
	state["threads"] = append(state["threads"].([]any), map[string]any{"id": "606000000000099", "ticketId": "605000000000001", "direction": "in",
		"channel": "EMAIL", "authorType": "END_USER", "authorId": "602000000000001", "content": "x", "createdTime": "2026-11-01T00:00:00Z"})
	doc.State, _ = json.Marshal(state)
	if err := (scenarioCodec{}).Validate(context.Background(), doc); err == nil || !strings.Contains(err.Error(), "is not seeded") {
		t.Fatalf("validate = %v, want unseeded author", err)
	}
}

func TestCompiledOpenAPIContract(t *testing.T) {
	resource := NewResource()
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, item := range spec.Paths.Map() {
		count += len(item.Operations())
	}
	if count != 33 {
		t.Fatalf("compiled operation count = %d, want 33", count)
	}
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestAuthAndOrgID(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-desk.v1.json")), &testIDs{})
	if code := request(t, handler, http.MethodGet, "/api/v1/myinfo", "", "wrong").Code; code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d", code)
	}
	bearer := httptest.NewRequest(http.MethodGet, "/api/v1/myinfo", nil)
	bearer.Header.Set("Authorization", "Bearer "+testToken)
	bearer.Header.Set("orgId", testOrg)
	rejected := httptest.NewRecorder()
	handler.ServeHTTP(rejected, bearer)
	if rejected.Code != http.StatusUnauthorized {
		t.Fatalf("Bearer scheme = %d, want 401: Zoho only accepts Zoho-oauthtoken", rejected.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/myinfo", nil)
	req.Header.Set("Authorization", "Zoho-oauthtoken "+testToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "orgId") {
		t.Fatalf("missing orgId = %d %s", recorder.Code, recorder.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/myinfo?orgId=999", nil)
	req.Header.Set("Authorization", "Zoho-oauthtoken "+testToken)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("wrong orgId = %d", recorder.Code)
	}
	code, me := do(t, handler, http.MethodGet, "/api/v1/myinfo", "")
	if code != 200 || me["emailId"] != "val@acme.example" {
		t.Fatalf("myinfo = %d %v", code, me)
	}
}

func TestTicketListsAndPaging(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-desk.v1.json")), &testIDs{})
	_, body := do(t, handler, http.MethodGet, "/api/v1/tickets?limit=2", "")
	if field(t, body["data"], "ticketNumber") != "101,102" {
		t.Fatalf("first page = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v1/tickets?from=2&limit=2", "")
	if field(t, body["data"], "ticketNumber") != "103" {
		t.Fatalf("second page = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v1/tickets?status=Closed", "")
	if field(t, body["data"], "ticketNumber") != "103" {
		t.Fatalf("closed = %v", body)
	}
	code, body := do(t, handler, http.MethodGet, "/api/v1/tickets?sortBy=createdTime&include=contacts&include=assignee", "")
	if body["data"] == nil {
		t.Fatalf("sorted with includes = %d %v", code, body)
	}
	first := body["data"].([]any)[0].(map[string]any)
	if first["ticketNumber"] != "103" || first["contact"].(map[string]any)["email"] != "ben@laketech.example" || first["assignee"].(map[string]any)["emailId"] != "harper@acme.example" {
		t.Fatalf("sorted with includes = %v", first)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v1/contacts/604000000000002/tickets", "")
	if field(t, body["data"], "ticketNumber") != "102,103" {
		t.Fatalf("by contact = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v1/tickets/605000000000001", "")
	if body["description"] == nil || body["cf"].(map[string]any)["cf_account_id"] != "ACC-1001" || body["threadCount"] != "1" || body["commentCount"] != "1" {
		t.Fatalf("ticket = %v", body)
	}
}

func TestTicketLifecycleThreadsAndComments(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-desk.v1.json")), &testIDs{})
	code, created := do(t, handler, http.MethodPost, "/api/v1/tickets",
		`{"subject":"Card declined abroad","departmentId":"601000000000001","description":"My card was declined in Lisbon.","contact":{"lastName":"Costa","firstName":"Rui","email":"rui@costa.example"},"priority":"High","cf":{"cf_account_id":"ACC-2002"}}`)
	if code != 200 || created["ticketNumber"] != "104" || created["status"] != "Open" || created["threadCount"] != "1" {
		t.Fatalf("create = %d %v", code, created)
	}
	id := created["id"].(string)
	if code, body := do(t, handler, http.MethodPost, "/api/v1/tickets", `{"subject":"no department"}`); code != 422 {
		t.Fatalf("missing department = %d %v", code, body)
	}
	code, contacts := do(t, handler, http.MethodGet, "/api/v1/contacts/search?email=rui@costa.example", "")
	if count, _ := contacts["count"].(float64); count != 1 {
		t.Logf("status %d", code)
		t.Fatalf("new contact = %v", contacts)
	}
	code, reply := do(t, handler, http.MethodPost, "/api/v1/tickets/"+id+"/sendReply", `{"channel":"EMAIL","fromEmailAddress":"support@acme.example","content":"<p>We added a travel notice. Please retry.</p>","contentType":"html"}`)
	if code != 200 || reply["direction"] != "out" || reply["to"] != "rui@costa.example" {
		t.Fatalf("reply = %d %v", code, reply)
	}
	if code, _ := do(t, handler, http.MethodPost, "/api/v1/tickets/"+id+"/sendReply", `{"channel":"EMAIL","fromEmailAddress":"support@acme.example"}`); code != 422 {
		t.Fatalf("empty reply = %d", code)
	}
	if code, body := do(t, handler, http.MethodPost, "/api/v1/tickets/"+id+"/sendReply", `{"channel":"EMAIL","content":"no sender"}`); code != 422 || !strings.Contains(fmt.Sprint(body), "fromEmailAddress") {
		t.Fatalf("email reply without fromEmailAddress = %d %v", code, body)
	}
	code, note := do(t, handler, http.MethodPost, "/api/v1/tickets/"+id+"/comments", `{"content":"Checked with the processor.","isPublic":false}`)
	if code != 200 || note["isPublic"] != false || note["commenterId"] != "602000000000001" {
		t.Fatalf("comment = %d %v", code, note)
	}
	_, threads := do(t, handler, http.MethodGet, "/api/v1/tickets/"+id+"/threads", "")
	if field(t, threads["data"], "direction") != "out,in" {
		t.Fatalf("threads newest first = %v", threads)
	}
	_, latest := do(t, handler, http.MethodGet, "/api/v1/tickets/"+id+"/latestThread?needIncomingThread=true", "")
	if latest["content"] != "My card was declined in Lisbon." {
		t.Fatalf("latest incoming = %v", latest)
	}
	_, conversation := do(t, handler, http.MethodGet, "/api/v1/tickets/"+id+"/conversations", "")
	if field(t, conversation["data"], "type") != "comment,thread,thread" || field(t, conversation["data"], "id") == "" {
		t.Fatalf("conversation = %v", conversation)
	}
	code, closed := do(t, handler, http.MethodPatch, "/api/v1/tickets/"+id, `{"status":"Closed","assigneeId":"602000000000002","cf":{"cf_resolution":"travel_notice"}}`)
	if code != 200 || closed["statusType"] != "Closed" || closed["closedTime"] == nil || closed["cf"].(map[string]any)["cf_account_id"] != "ACC-2002" {
		t.Fatalf("close = %d %v", code, closed)
	}
	if code, _ := do(t, handler, http.MethodPatch, "/api/v1/tickets/"+id, `{"status":"Pending Forever"}`); code != 422 {
		t.Fatalf("invalid status = %d", code)
	}
	if code, _ := do(t, handler, http.MethodPatch, "/api/v1/tickets/"+id, `{"assigneeId":"123"}`); code != 422 {
		t.Fatalf("unknown assignee = %d", code)
	}
	_, tags := do(t, handler, http.MethodPost, "/api/v1/tickets/"+id+"/associateTag", `{"tags":["travel","card"]}`)
	if field(t, tags["data"], "name") != "travel,card" {
		t.Fatalf("tags = %v", tags)
	}
	_, tags = do(t, handler, http.MethodPost, "/api/v1/tickets/"+id+"/dissociateTag", `{"tags":["travel"]}`)
	if field(t, tags["data"], "name") != "card" {
		t.Fatalf("dissociate = %v", tags)
	}
	if code, _ := do(t, handler, http.MethodGet, "/api/v1/tickets/1", ""); code != 404 {
		t.Fatalf("missing ticket = %d", code)
	}
}

func TestSearch(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-desk.v1.json")), &testIDs{})
	cases := []struct{ path, key, want string }{
		{"/api/v1/tickets/search?_all=INV-4812", "ticketNumber", "101"},
		{"/api/v1/tickets/search?_all=okta", "ticketNumber", "102"},
		{"/api/v1/tickets/search?subject=refund*", "ticketNumber", "101"},
		{"/api/v1/tickets/search?email=ben@laketech.example&status=Open", "ticketNumber", "102"},
		{"/api/v1/tickets/search?customField1=cf_account_id:ACC-1001", "ticketNumber", "101"},
		{"/api/v1/tickets/search?createdTimeRange=2026-11-10T00:00:00.000Z,2026-11-30T00:00:00.000Z&sortBy=createdTime", "ticketNumber", "101,102"},
		{"/api/v1/tickets/search?_all=export&status=Closed", "ticketNumber", "103"},
		{"/api/v1/contacts/search?_all=northwind", "email", "dana@northwind.example"},
		{"/api/v1/accounts/search?accountName=north*", "accountName", "Northwind"},
		{"/api/v1/articles/search?_all=refund", "permalink", "how-refunds-work"},
		{"/api/v1/articles/search?_all=%22re-upload+the+metadata%22", "permalink", "rotating-sso-certificate"},
	}
	for _, tc := range cases {
		code, body := do(t, handler, http.MethodGet, tc.path, "")
		if code != 200 {
			t.Fatalf("%s = %d %v", tc.path, code, body)
		}
		if got := field(t, body["data"], tc.key); got != tc.want {
			t.Errorf("%s = %s, want %s", tc.path, got, tc.want)
		}
	}
	if code, _ := do(t, handler, http.MethodGet, "/api/v1/tickets/search?limit=5", ""); code != 422 {
		t.Fatalf("search without terms = %d", code)
	}
	_, body := do(t, handler, http.MethodGet, "/api/v1/articles/609000000000001", "")
	if !strings.Contains(fmt.Sprint(body["answer"]), "5-10 business days") {
		t.Fatalf("article = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v1/articles/search?_all=30+days", "")
	if len(body["data"].([]any)) != 0 {
		t.Fatalf("draft article leaked into search: %v", body)
	}
	recorder := request(t, handler, http.MethodGet, "/api/v1/calls", "", testToken)
	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "URL_NOT_FOUND") {
		t.Fatalf("unimplemented = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestTwoZohoDeskInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, "acme-desk.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	if code, _ := do(t, first, http.MethodPost, "/api/v1/tickets/605000000000001/sendReply", `{"channel":"EMAIL","fromEmailAddress":"support@acme.example","content":"Refund approved."}`); code != 200 {
		t.Fatalf("reply = %d", code)
	}
	_, body := do(t, second, http.MethodGet, "/api/v1/tickets/605000000000001/threads", "")
	if len(body["data"].([]any)) != 1 {
		t.Fatalf("second instance leaked state: %v", body)
	}
}
