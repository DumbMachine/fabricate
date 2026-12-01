package helpscout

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
	"github.com/dumbmachine/fabricate/resources/helpscout/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_helpscout_test_token"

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "helpscout.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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

func embedded(t *testing.T, body any, key string) any {
	t.Helper()
	m, ok := body.(map[string]any)
	if !ok {
		t.Fatalf("expected a HAL page, got %v", body)
	}
	return m["_embedded"].(map[string]any)[key]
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
	if count != 15 {
		t.Fatalf("compiled operation count = %d, want 15", count)
	}
	resource := NewResource()
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestTokenEndpointAndReads(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-inbox.v1.json")), &testIDs{})
	for form, want := range map[string]int{
		"grant_type=client_credentials&client_id=app&client_secret=secret": 200,
		"grant_type=client_credentials&client_id=app":                      400,
	} {
		req := httptest.NewRequest(http.MethodPost, "/v2/oauth2/token", strings.NewReader(form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, req)
		if recorder.Code != want || want == 200 && !strings.Contains(recorder.Body.String(), testToken) {
			t.Fatalf("token %s = %d %s", form, recorder.Code, recorder.Body.String())
		}
	}
	if code := request(t, handler, http.MethodGet, "/v2/users/me", "", "wrong").Code; code != 401 {
		t.Fatalf("wrong token = %d", code)
	}
	_, body := do(t, handler, http.MethodGet, "/v2/conversations", "")
	if ids(t, embedded(t, body, "conversations")) != "102,101" {
		t.Fatalf("default list is active only, newest first: %v", body)
	}
	cases := []struct{ path, want string }{
		{"/v2/conversations?status=all&query=" + url.QueryEscape(`(body:"INV-4812")`), "101"},
		{"/v2/conversations?status=all&query=" + url.QueryEscape(`(email:"ben@laketech.example" AND NOT status:"closed")`), "102"},
		{"/v2/conversations?status=all&query=" + url.QueryEscape(`(tag:"refund" OR subject:"export")`), "101,103"},
		{"/v2/conversations?status=all&query=" + url.QueryEscape(`(okta)`), "102"},
		{"/v2/conversations?status=all&query=" + url.QueryEscape(`(email:"*@laketech.example")`), "102,103"},
		{"/v2/conversations?status=closed", "103"},
		{"/v2/conversations?status=all&tag=refund", "101"},
	}
	for _, tc := range cases {
		code, body := do(t, handler, http.MethodGet, tc.path, "")
		if code != 200 {
			t.Fatalf("%s = %d %v", tc.path, code, body)
		}
		if got := ids(t, embedded(t, body, "conversations")); got != tc.want {
			t.Errorf("%s = %s, want %s", tc.path, got, tc.want)
		}
	}
	if code, _ := do(t, handler, http.MethodGet, "/v2/conversations?query="+url.QueryEscape(`(body:"unterminated)`), ""); code != 400 {
		t.Fatalf("bad query = %d", code)
	}
	_, conv := do(t, handler, http.MethodGet, "/v2/conversations/101?embed=threads", "")
	threads := conv.(map[string]any)["_embedded"].(map[string]any)["threads"].([]any)
	if len(threads) != 2 || threads[0].(map[string]any)["type"] != "note" {
		t.Fatalf("embedded threads newest first = %v", threads)
	}
	_, customers := do(t, handler, http.MethodGet, "/v2/customers?query="+url.QueryEscape(`(email:"dana@northwind.example")`), "")
	if ids(t, embedded(t, customers, "customers")) != "31" {
		t.Fatalf("customer search = %v", customers)
	}
	_, replies := do(t, handler, http.MethodGet, "/v2/mailboxes/21/saved-replies", "")
	if ids(t, replies) != "301" {
		t.Fatalf("saved replies = %v", replies)
	}
	_, reply := do(t, handler, http.MethodGet, "/v2/mailboxes/21/saved-replies/301", "")
	if !strings.Contains(fmt.Sprint(reply), "5-10 business days") {
		t.Fatalf("saved reply = %v", reply)
	}
	if recorder := request(t, handler, http.MethodGet, "/v2/workflows", "", testToken); recorder.Code != 404 {
		t.Fatalf("unimplemented = %d", recorder.Code)
	}
}

func TestConversationLifecycle(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-inbox.v1.json")), &testIDs{})
	recorder := request(t, handler, http.MethodPost, "/v2/conversations",
		`{"subject":"Card declined","customer":{"email":"rui@costa.example","firstName":"Rui"},"mailboxId":21,"type":"email","status":"active","threads":[{"type":"customer","text":"My card was declined in Lisbon."}],"tags":["Travel"]}`, testToken)
	id := recorder.Header().Get("Resource-ID")
	if recorder.Code != 201 || id == "" || recorder.Body.Len() != 0 {
		t.Fatalf("create = %d %q %s", recorder.Code, id, recorder.Body.String())
	}
	_, conv := do(t, handler, http.MethodGet, "/v2/conversations/"+id, "")
	customer := conv.(map[string]any)["primaryCustomer"].(map[string]any)
	if customer["email"] != "rui@costa.example" || conv.(map[string]any)["number"].(float64) != 1004 {
		t.Fatalf("created conversation = %v", conv)
	}
	if code, body := do(t, handler, http.MethodPost, "/v2/conversations/"+id+"/reply", `{"text":"hi"}`); code != 400 || !strings.Contains(fmt.Sprint(body), "customer") {
		t.Fatalf("reply without customer = %d %v", code, body)
	}
	customerID := fmt.Sprint(int64(customer["id"].(float64)))
	recorder = request(t, handler, http.MethodPost, "/v2/conversations/"+id+"/reply", `{"customer":{"id":`+customerID+`},"text":"We added a travel notice.","status":"pending"}`, testToken)
	if recorder.Code != 201 || recorder.Header().Get("Resource-ID") == "" {
		t.Fatalf("reply = %d %s", recorder.Code, recorder.Body.String())
	}
	if code := request(t, handler, http.MethodPost, "/v2/conversations/"+id+"/notes", `{"text":"Checked the processor."}`, testToken).Code; code != 201 {
		t.Fatalf("note = %d", code)
	}
	for _, patch := range []string{`{"op":"replace","path":"/assignTo","value":12}`, `{"op":"replace","path":"/status","value":"closed"}`} {
		if code := request(t, handler, http.MethodPatch, "/v2/conversations/"+id, patch, testToken).Code; code != 204 {
			t.Fatalf("patch %s = %d", patch, code)
		}
	}
	if code, _ := do(t, handler, http.MethodPatch, "/v2/conversations/"+id, `{"op":"replace","path":"/status","value":"done"}`); code != 400 {
		t.Fatalf("bad status = %d", code)
	}
	if code := request(t, handler, http.MethodPut, "/v2/conversations/"+id+"/tags", `{"tags":["travel","vip"]}`, testToken).Code; code != 204 {
		t.Fatalf("tags = %d", code)
	}
	_, conv = do(t, handler, http.MethodGet, "/v2/conversations/"+id, "")
	c := conv.(map[string]any)
	if c["status"] != "closed" || c["assignee"].(map[string]any)["email"] != "harper@acme.example" || len(c["tags"].([]any)) != 2 || c["threads"].(float64) != 3 {
		t.Fatalf("after updates = %v", conv)
	}
	_, threads := do(t, handler, http.MethodGet, "/v2/conversations/"+id+"/threads", "")
	if got := embedded(t, threads, "threads").([]any)[0].(map[string]any)["type"]; got != "note" {
		t.Fatalf("threads newest first: %v", got)
	}
	if code, _ := do(t, handler, http.MethodGet, "/v2/conversations/999", ""); code != 404 {
		t.Fatalf("missing = %d", code)
	}
}

func TestTwoHelpScoutInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, "acme-inbox.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	request(t, first, http.MethodPost, "/v2/conversations/101/notes", `{"text":"Refund approved."}`, testToken)
	_, conv := do(t, second, http.MethodGet, "/v2/conversations/101", "")
	if conv.(map[string]any)["threads"].(float64) != 2 {
		t.Fatalf("second instance leaked state: %v", conv)
	}
}
