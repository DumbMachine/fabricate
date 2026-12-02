package zendesk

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
	"github.com/dumbmachine/fabricate/resources/zendesk/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_zendesk_test_token"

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "zendesk.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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

func ids(t *testing.T, list any) []int {
	t.Helper()
	var out []int
	for _, item := range list.([]any) {
		out = append(out, int(item.(map[string]any)["id"].(float64)))
	}
	return out
}

func TestScenariosValidateAndRoundTrip(t *testing.T) {
	for _, name := range []string{"minimal.v1.json", "acme-support.v1.json"} {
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

func TestScenarioRejectsDanglingReferences(t *testing.T) {
	doc := loadScenario(t, "acme-support.v1.json")
	var state map[string]any
	_ = json.Unmarshal(doc.State, &state)
	state["comments"] = append(state["comments"].([]any), map[string]any{"id": 99, "ticket_id": 404, "author_id": 1, "body": "x", "created_at": "2026-11-01T00:00:00Z"})
	doc.State, _ = json.Marshal(state)
	if err := (scenarioCodec{}).Validate(context.Background(), doc); err == nil || !strings.Contains(err.Error(), "unknown ticket 404") {
		t.Fatalf("validate = %v, want unknown ticket error", err)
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
	if count != 30 {
		t.Fatalf("compiled operation count = %d, want 30", count)
	}
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestAuthAcceptsBearerAndAPITokenBasic(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-support.v1.json")), &testIDs{})
	if code := request(t, handler, http.MethodGet, "/api/v2/users/me", "", "").Code; code != http.StatusUnauthorized {
		t.Fatalf("anonymous = %d, want 401", code)
	}
	if code := request(t, handler, http.MethodGet, "/api/v2/users/me", "", "wrong").Code; code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d, want 401", code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/users/me", nil)
	req.SetBasicAuth("val@acme.example/token", testToken)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"val@acme.example"`) {
		t.Fatalf("basic api token = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestTicketListsPageByOffsetAndCursor(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-support.v1.json")), &testIDs{})
	code, body := do(t, handler, http.MethodGet, "/api/v2/tickets?per_page=2&page=2", "")
	if code != 200 || fmt.Sprint(ids(t, body["tickets"])) != "[3 4]" || body["count"].(float64) != 5 {
		t.Fatalf("offset page = %d %v", code, body)
	}
	if next, _ := body["next_page"].(string); !strings.Contains(next, "page=3") {
		t.Fatalf("next_page = %v", body["next_page"])
	}
	code, body = do(t, handler, http.MethodGet, "/api/v2/tickets?page%5Bsize%5D=2", "")
	meta := body["meta"].(map[string]any)
	if code != 200 || fmt.Sprint(ids(t, body["tickets"])) != "[1 2]" || meta["has_more"] != true {
		t.Fatalf("cursor page = %d %v", code, body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/tickets?page%5Bsize%5D=2&page%5Bafter%5D="+meta["after_cursor"].(string), "")
	if fmt.Sprint(ids(t, body["tickets"])) != "[3 4]" {
		t.Fatalf("cursor next = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/tickets/1?include=users,organizations", "")
	if len(body["users"].([]any)) != 2 || len(body["organizations"].([]any)) != 1 {
		t.Fatalf("sideloads = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/users/11/tickets/requested", "")
	if fmt.Sprint(ids(t, body["tickets"])) != "[2 4]" {
		t.Fatalf("requested tickets = %v", body)
	}
}

func TestSearchLanguage(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-support.v1.json")), &testIDs{})
	cases := []struct{ query, want string }{
		{"type:ticket status<solved", "[4 2 1]"},
		{"type:ticket status:open status:new", "[]"},
		{"type:ticket requester:dana@northwind.example", "[1 5]"},
		{"type:ticket INV-4812", "[1]"},
		{`type:ticket "certificate rotation"`, "[2]"},
		{"type:ticket tags:refund", "[1]"},
		{"type:ticket -tags:sso status<solved", "[4 1]"},
		{"type:ticket assignee:none", "[2]"},
		{"type:ticket organization:northwind status:open", "[1]"},
		{"type:ticket custom_field_360002:ACC-1001", "[1]"},
		{"type:ticket created>2026-11-10", "[4 2]"},
		{"type:ticket created>3days", "[4 2]"},
		{"type:ticket created>4days", "[4 2 1]"},
		{"type:ticket priority>=high", "[2 1]"},
		{"type:ticket refund*", "[1]"},
		{"type:ticket comment:\"finance approval\"", "[1]"},
		{"type:user email:*@northwind.example", "[10]"},
		{"type:user role:agent", "[2]"},
		{"type:organization enterprise", "[]"},
		{"type:organization tags:enterprise", "[100]"},
	}
	for _, tc := range cases {
		code, body := do(t, handler, http.MethodGet, "/api/v2/search?query="+url.QueryEscape(tc.query), "")
		if code != 200 {
			t.Fatalf("%q = %d %v", tc.query, code, body)
		}
		if got := fmt.Sprint(ids(t, body["results"])); got != tc.want {
			t.Errorf("%q = %s, want %s", tc.query, got, tc.want)
		}
	}
	_, body := do(t, handler, http.MethodGet, "/api/v2/search?query=type%3Aticket+refund", "")
	first := body["results"].([]any)[0].(map[string]any)
	if first["result_type"] != "ticket" || first["subject"] != "Refund for duplicate invoice INV-4812" {
		t.Fatalf("search result shape = %v", first)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/search/count?query=type%3Aticket+status%3Copen", "")
	if body["count"].(float64) != 1 {
		t.Fatalf("count = %v", body)
	}
	code, body := do(t, handler, http.MethodGet, "/api/v2/search?query=type%3Awidget", "")
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("unsupported type = %d %v", code, body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/users/search?query=okafor", "")
	if fmt.Sprint(ids(t, body["users"])) != "[11]" {
		t.Fatalf("users search = %v", body)
	}
}

func TestTicketLifecycle(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-support.v1.json")), &testIDs{})
	code, body := do(t, handler, http.MethodPost, "/api/v2/tickets",
		`{"ticket":{"subject":"Card declined abroad","comment":{"body":"My card was declined in Lisbon."},"requester":{"name":"Rui Costa","email":"rui@costa.example"},"priority":"high","tags":["Travel Card"],"custom_fields":[{"id":360002,"value":"ACC-2002"}]}}`)
	ticket := body["ticket"].(map[string]any)
	if code != http.StatusCreated || ticket["id"].(float64) != 6 || ticket["status"] != "new" || fmt.Sprint(ticket["tags"]) != "[travel_card]" {
		t.Fatalf("create = %d %v", code, body)
	}
	_, users := do(t, handler, http.MethodGet, "/api/v2/users/search?query=email%3Arui%40costa.example", "")
	if len(users["users"].([]any)) != 1 {
		t.Fatalf("new requester not created: %v", users)
	}
	code, body = do(t, handler, http.MethodPut, "/api/v2/tickets/6", `{"ticket":{"comment":{"body":"Checking with the card processor.","public":false}}}`)
	if code != 200 || body["ticket"].(map[string]any)["status"] != "open" {
		t.Fatalf("private note on new ticket = %d %v", code, body)
	}
	code, body = do(t, handler, http.MethodPut, "/api/v2/tickets/6", `{"ticket":{"status":"solved","assignee_id":2,"additional_tags":["resolved_by_ai"],"comment":{"body":"Travel notice added; please retry.","public":true}}}`)
	ticket = body["ticket"].(map[string]any)
	if code != 200 || ticket["status"] != "solved" || fmt.Sprint(ticket["tags"]) != "[travel_card resolved_by_ai]" {
		t.Fatalf("solve = %d %v", code, body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/tickets/6/comments", "")
	comments := body["comments"].([]any)
	if len(comments) != 3 || comments[1].(map[string]any)["public"] != false || comments[2].(map[string]any)["author_id"].(float64) != 1 {
		t.Fatalf("comments = %v", comments)
	}
	code, body = do(t, handler, http.MethodPut, "/api/v2/tickets/2", `{"ticket":{"status":"solved"}}`)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("solve without assignee = %d %v", code, body)
	}
	code, body = do(t, handler, http.MethodPut, "/api/v2/tickets/5", `{"ticket":{"comment":{"body":"reopen?"}}}`)
	if code != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body), "closed prevents ticket update") {
		t.Fatalf("update closed = %d %v", code, body)
	}
	code, body = do(t, handler, http.MethodPut, "/api/v2/tickets/1", `{"ticket":{"custom_fields":[{"id":999,"value":"x"}]}}`)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field = %d %v", code, body)
	}
	if code, _ := do(t, handler, http.MethodGet, "/api/v2/tickets/404", ""); code != http.StatusNotFound {
		t.Fatalf("missing ticket = %d", code)
	}
	_, body = do(t, handler, http.MethodPut, "/api/v2/tickets/4/tags", `{"tags":["Escalated"]}`)
	if fmt.Sprint(body["tags"]) != "[api rate_limit escalated]" {
		t.Fatalf("add tags = %v", body)
	}
	code, body = do(t, handler, http.MethodPost, "/api/v2/tickets/4/tags", `{"tags":["only"]}`)
	if code != http.StatusCreated || fmt.Sprint(body["tags"]) != "[only]" {
		t.Fatalf("set tags = %d %v", code, body)
	}
}

func TestMacrosFieldsAndUnknownRoutes(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-support.v1.json")), &testIDs{})
	_, body := do(t, handler, http.MethodGet, "/api/v2/macros/active", "")
	if fmt.Sprint(ids(t, body["macros"])) != "[500 501]" {
		t.Fatalf("active macros = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/macros/500", "")
	if !strings.Contains(fmt.Sprint(body), "5-10 business days") {
		t.Fatalf("macro = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/ticket_fields", "")
	if len(body["ticket_fields"].([]any)) != len(systemFields)+2 {
		t.Fatalf("ticket fields = %v", body)
	}
	recorder := request(t, handler, http.MethodGet, "/api/v2/satisfaction_ratings", "", testToken)
	if recorder.Code != http.StatusNotFound || !strings.Contains(recorder.Body.String(), "InvalidEndpoint") {
		t.Fatalf("unimplemented = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestTwoZendeskInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, "acme-support.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	if code, _ := do(t, first, http.MethodPut, "/api/v2/tickets/1", `{"ticket":{"comment":{"body":"Refund approved."}}}`); code != 200 {
		t.Fatalf("update = %d", code)
	}
	_, body := do(t, second, http.MethodGet, "/api/v2/tickets/1/comments", "")
	if len(body["comments"].([]any)) != 2 {
		t.Fatalf("second instance leaked state: %v", body)
	}
}

func TestHelpCenter(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-support.v1.json")), &testIDs{})
	_, body := do(t, handler, http.MethodGet, "/api/v2/help_center/articles?per_page=2", "")
	if fmt.Sprint(ids(t, body["articles"])) != "[920 921]" || body["count"].(float64) != 3 || body["next_page"] == nil {
		t.Fatalf("articles page = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/help_center/en-us/articles/920", "")
	if article := body["article"].(map[string]any); !strings.Contains(article["body"].(string), "5-10 business days") {
		t.Fatalf("locale article = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/help_center/en-us/sections", "")
	if fmt.Sprint(ids(t, body["sections"])) != "[910 911]" {
		t.Fatalf("locale sections = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/help_center/categories/901/articles", "")
	if fmt.Sprint(ids(t, body["articles"])) != "[921]" {
		t.Fatalf("category articles = %v", body)
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/help_center/sections/910/articles?label_names=refund", "")
	if fmt.Sprint(ids(t, body["articles"])) != "[920]" {
		t.Fatalf("section articles by label = %v", body)
	}
	cases := []struct{ query, want string }{
		{"query=refund", "[920]"},
		{"query=refunds+duplicate", "[920]"},
		{"query=%22re-upload+the+metadata%22", "[921]"},
		{"query=certificate&category=900", "[]"},
		{"label_names=sso", "[921]"},
		{"query=30+days", "[]"},
	}
	for _, tc := range cases {
		code, body := do(t, handler, http.MethodGet, "/api/v2/help_center/articles/search?"+tc.query, "")
		if code != 200 {
			t.Fatalf("%s = %d %v", tc.query, code, body)
		}
		if got := fmt.Sprint(ids(t, body["results"])); got != tc.want {
			t.Errorf("search %s = %s, want %s", tc.query, got, tc.want)
		}
	}
	_, body = do(t, handler, http.MethodGet, "/api/v2/help_center/articles/search?query=refund", "")
	hit := body["results"].([]any)[0].(map[string]any)
	if hit["result_type"] != "article" || !strings.Contains(hit["snippet"].(string), "Refunds go back") {
		t.Fatalf("search hit = %v", hit)
	}
	if code, _ := do(t, handler, http.MethodGet, "/api/v2/help_center/articles/search", ""); code != http.StatusBadRequest {
		t.Fatalf("search without terms = %d", code)
	}
	if code, _ := do(t, handler, http.MethodGet, "/api/v2/help_center/articles/404", ""); code != http.StatusNotFound {
		t.Fatalf("missing article = %d", code)
	}
}
