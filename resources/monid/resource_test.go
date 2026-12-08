package monid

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
	"github.com/dumbmachine/fabricate/resources/monid/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_monid_test_token"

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "monid.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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
	return server.Handler()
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

func TestAcmeScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "acme-workspace.v1.json")
	codec := scenarioCodec{}
	if err := codec.Validate(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t, doc)
	dumped, err := codec.Dump(context.Background(), db, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(doc)
	after, _ := scenario.CanonicalJSON(dumped)
	if string(before) != string(after) {
		t.Fatalf("load/dump changed the baseline:\nbefore=%s\nafter=%s", before, after)
	}
}

func TestCompiledOpenAPIContractIsValid(t *testing.T) {
	resource := NewResource()
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.OperationID == "" {
				t.Fatalf("%s %s has no operationId", method, path)
			}
			if previous, exists := seen[operation.OperationID]; exists {
				t.Fatalf("operationId %q is duplicated by %s and %s %s", operation.OperationID, previous, method, path)
			}
			seen[operation.OperationID] = method + " " + path
		}
	}
	if len(seen) != 12 {
		t.Fatalf("compiled operation count = %d, want 12", len(seen))
	}
	contract := resource.Contract()
	if got, want := resource.Descriptor().OpenAPIDigest, scenarioDigest(contract.OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

func TestAcmeWorkspaceReadWriteRead(t *testing.T) {
	db := openTestDB(t, loadScenario(t, "acme-workspace.v1.json"))
	handler := newTestHandler(t, db, &testIDs{})

	unauthorized := request(t, handler, http.MethodGet, "/v1/auth/whoami", "", "")
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized = %d %s", unauthorized.Code, unauthorized.Body.String())
	}

	whoami := request(t, handler, http.MethodGet, "/v1/auth/whoami", "", testToken)
	if whoami.Code != http.StatusOK || !strings.Contains(whoami.Body.String(), `"val@acme.example"`) {
		t.Fatalf("whoami = %d %s", whoami.Code, whoami.Body.String())
	}

	workspaces := request(t, handler, http.MethodGet, "/v1/auth/workspaces", "", testToken)
	if workspaces.Code != http.StatusOK || !strings.Contains(workspaces.Body.String(), `"org_acme"`) {
		t.Fatalf("workspaces = %d %s", workspaces.Code, workspaces.Body.String())
	}

	balance := request(t, handler, http.MethodGet, "/v1/wallet/balance", "", testToken)
	if balance.Code != http.StatusOK || !strings.Contains(balance.Body.String(), `"value":25`) {
		t.Fatalf("balance = %d %s", balance.Code, balance.Body.String())
	}

	activities := request(t, handler, http.MethodGet, "/v1/wallet/activities", "", testToken)
	if activities.Code != http.StatusOK || !strings.Contains(activities.Body.String(), `"act_acme_topup"`) {
		t.Fatalf("activities = %d %s", activities.Code, activities.Body.String())
	}

	discover := request(t, handler, http.MethodPost, "/v1/discover", `{"query":"people enrichment"}`, testToken)
	if discover.Code != http.StatusOK || !strings.Contains(discover.Body.String(), `"/people/match"`) {
		t.Fatalf("discover = %d %s", discover.Code, discover.Body.String())
	}

	inspect := request(t, handler, http.MethodPost, "/v1/inspect", `{"provider":"apollo","endpoint":"/people/match"}`, testToken)
	if inspect.Code != http.StatusOK || !strings.Contains(inspect.Body.String(), `"apollo:/people/match"`) {
		t.Fatalf("inspect = %d %s", inspect.Code, inspect.Body.String())
	}

	created := request(t, handler, http.MethodPost, "/v1/run", `{"provider":"apollo","endpoint":"/people/match","input":{"email":"dana@northwind.example"}}`, testToken)
	if created.Code != http.StatusOK || !strings.Contains(created.Body.String(), `"Dana Whitfield"`) {
		t.Fatalf("run = %d %s", created.Code, created.Body.String())
	}

	var wallet struct {
		Balance struct{ Value float64 }
	}
	if err := json.Unmarshal(request(t, handler, http.MethodGet, "/v1/wallet/balance", "", testToken).Body.Bytes(), &wallet); err != nil {
		t.Fatal(err)
	}
	if wallet.Balance.Value >= 25 {
		t.Fatalf("wallet was not debited: %+v", wallet)
	}

	stopped := request(t, handler, http.MethodPost, "/v1/runs/monid.run-0001/stop", "", testToken)
	if stopped.Code != http.StatusConflict {
		t.Fatalf("stop completed run = %d %s", stopped.Code, stopped.Body.String())
	}

	persisted := request(t, handler, http.MethodGet, "/v1/runs/monid.run-0001", "", testToken)
	if persisted.Code != http.StatusOK || !strings.Contains(persisted.Body.String(), `"dana@northwind.example"`) {
		t.Fatalf("persisted run = %d %s", persisted.Code, persisted.Body.String())
	}

	listed := request(t, handler, http.MethodGet, "/v1/runs", "", testToken)
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"monid.run-0001"`) {
		t.Fatalf("list runs = %d %s", listed.Code, listed.Body.String())
	}

	categories := request(t, handler, http.MethodGet, "/public/v1/categories", "", "")
	if categories.Code != http.StatusOK || !strings.Contains(categories.Body.String(), `"people-enrichment"`) {
		t.Fatalf("public categories = %d %s", categories.Code, categories.Body.String())
	}

	endpoints := request(t, handler, http.MethodGet, "/public/v1/endpoints?category=apollo", "", "")
	if endpoints.Code != http.StatusOK || !strings.Contains(endpoints.Body.String(), `"total":3`) {
		t.Fatalf("public endpoints = %d %s", endpoints.Code, endpoints.Body.String())
	}

	pdl := request(t, handler, http.MethodPost, "/v1/run", `{"provider":"pdl","endpoint":"/v5/person/enrich","input":{"email":"dana@northwind.example"}}`, testToken)
	if pdl.Code != http.StatusOK || !strings.Contains(pdl.Body.String(), `"pdl_dana_whitfield"`) {
		t.Fatalf("pdl enrich = %d %s", pdl.Code, pdl.Body.String())
	}

	hunter := request(t, handler, http.MethodPost, "/v1/run", `{"provider":"hunterio","endpoint":"/email-finder","input":{"first_name":"Dana","last_name":"Whitfield","domain":"northwind.example"}}`, testToken)
	if hunter.Code != http.StatusOK || !strings.Contains(hunter.Body.String(), `"score":96`) {
		t.Fatalf("hunter finder = %d %s", hunter.Code, hunter.Body.String())
	}
}

func TestCatalogRunMatchesSeededResult(t *testing.T) {
	raw := []byte(`{
  "$contract": "fabricate.scenario",
  "$contractVersion": 1,
  "$id": "monid.catalog-run.v1",
  "$resource": "monid",
  "$resourceVersion": "v1",
  "state": {
    "user": {"userId": "user_val", "username": "val", "metadata": {}, "createdAt": "2026-01-15T09:00:00.000Z", "updatedAt": "2026-01-15T09:00:00.000Z"},
    "workspace": {"workspaceId": "org_acme", "name": "Acme", "slug": "acme-inc", "metadata": {}, "createdAt": "2026-01-15T09:00:00.000Z", "updatedAt": "2026-01-15T09:00:00.000Z"},
    "wallet": {"balance": {"value": 10, "currency": "USD"}, "held": {"value": 0, "currency": "USD"}},
    "activities": [],
    "categories": [{"id": "people-enrichment", "displayName": "People Search & Enrichment", "description": "Find people.", "kind": "category"}],
    "endpoints": [{
      "provider": "apollo",
      "providerName": "Apollo",
      "endpoint": "/people/match",
      "summary": "Apollo People Enrichment",
      "method": "POST",
      "description": "Enrich one person with verified contact and profile data.",
      "price": {"type": "PER_CALL", "amount": {"value": 0.05, "currency": "USD"}},
      "tags": ["verified"],
      "categories": ["apollo", "people-enrichment"],
      "input": {"bodyType": "json", "body": {"type": "object", "properties": {"email": {"type": "string"}}}}
    }],
    "results": [{
      "id": "apollo-match-dana",
      "provider": "apollo",
      "endpoint": "/people/match",
      "when": {"email": "dana@northwind.example"},
      "httpStatus": 200,
      "output": {"person": {"name": "Dana Whitfield", "email": "dana@northwind.example"}}
    }],
    "runs": []
  }
}`)
	doc, err := scenario.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t, doc)
	handler := newTestHandler(t, db, &testIDs{})

	discover := request(t, handler, http.MethodPost, "/v1/discover", `{"query":"apollo people enrichment"}`, testToken)
	if discover.Code != http.StatusOK || !strings.Contains(discover.Body.String(), `"/people/match"`) {
		t.Fatalf("discover = %d %s", discover.Code, discover.Body.String())
	}

	inspect := request(t, handler, http.MethodPost, "/v1/inspect", `{"provider":"apollo","endpoint":"/people/match"}`, testToken)
	if inspect.Code != http.StatusOK || !strings.Contains(inspect.Body.String(), `"apollo:/people/match"`) {
		t.Fatalf("inspect = %d %s", inspect.Code, inspect.Body.String())
	}

	miss := request(t, handler, http.MethodPost, "/v1/run", `{"provider":"apollo","endpoint":"/people/match","input":{"email":"nobody@missing.example"}}`, testToken)
	if miss.Code != http.StatusOK || !strings.Contains(miss.Body.String(), `"status":"COMPLETED"`) || !strings.Contains(miss.Body.String(), `"httpStatus":404`) {
		t.Fatalf("run miss = %d %s", miss.Code, miss.Body.String())
	}

	hit := request(t, handler, http.MethodPost, "/v1/run", `{"provider":"apollo","endpoint":"/people/match","input":{"email":"dana@northwind.example"}}`, testToken)
	if hit.Code != http.StatusOK || !strings.Contains(hit.Body.String(), `"Dana Whitfield"`) {
		t.Fatalf("run hit = %d %s", hit.Code, hit.Body.String())
	}

	runID := "monid.run-0002"
	got := request(t, handler, http.MethodGet, "/v1/runs/"+runID, "", testToken)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"dana@northwind.example"`) {
		t.Fatalf("get run = %d %s", got.Code, got.Body.String())
	}

	listed := request(t, handler, http.MethodGet, "/public/v1/endpoints?category=people-enrichment", "", "")
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), `"total":1`) {
		t.Fatalf("public endpoints = %d %s", listed.Code, listed.Body.String())
	}
}

func TestRunRejectedWhenWalletCannotCoverPrice(t *testing.T) {
	raw := []byte(`{
  "$contract": "fabricate.scenario",
  "$contractVersion": 1,
  "$id": "monid.broke.v1",
  "$resource": "monid",
  "$resourceVersion": "v1",
  "state": {
    "user": {"userId": "user_val", "username": "val", "metadata": {}, "createdAt": "2026-01-15T09:00:00.000Z", "updatedAt": "2026-01-15T09:00:00.000Z"},
    "workspace": {"workspaceId": "org_acme", "name": "Acme", "slug": "acme-inc", "metadata": {}, "createdAt": "2026-01-15T09:00:00.000Z", "updatedAt": "2026-01-15T09:00:00.000Z"},
    "wallet": {"balance": {"value": 0, "currency": "USD"}, "held": {"value": 0, "currency": "USD"}},
    "activities": [],
    "categories": [],
    "endpoints": [{
      "provider": "apollo",
      "endpoint": "/people/match",
      "description": "Enrich one person.",
      "price": {"type": "PER_CALL", "amount": {"value": 0.05, "currency": "USD"}},
      "tags": [],
      "categories": ["apollo"]
    }],
    "results": [{
      "id": "apollo-match-dana",
      "provider": "apollo",
      "endpoint": "/people/match",
      "when": {"email": "dana@northwind.example"},
      "httpStatus": 200,
      "output": {"person": {"name": "Dana Whitfield"}}
    }],
    "runs": []
  }
}`)
	doc, err := scenario.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	handler := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	got := request(t, handler, http.MethodPost, "/v1/run", `{"provider":"apollo","endpoint":"/people/match","input":{"email":"dana@northwind.example"}}`, testToken)
	if got.Code != http.StatusPaymentRequired || !strings.Contains(got.Body.String(), "insufficient wallet balance") {
		t.Fatalf("broke run = %d %s", got.Code, got.Body.String())
	}
	listed := request(t, handler, http.MethodGet, "/v1/runs", "", testToken)
	if listed.Code != http.StatusOK || strings.Contains(listed.Body.String(), `"runId"`) {
		t.Fatalf("insufficient funds must not persist a run: %s", listed.Body.String())
	}
}
