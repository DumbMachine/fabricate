package stripe

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/resources/stripe/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "sk_test_fabricate_token"

var testNow = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "stripe.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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
	server, err := NewResource().NewServer(context.Background(), httpresource.ServerDependencies{
		DB: db, Clock: httpresource.FixedClock{Time: testNow},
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
	if body != "" || method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder, dest any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body.String(), err)
	}
}

func TestAcmeScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "acme-billing.v1.json")
	codec := scenarioCodec{}
	if err := codec.Validate(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t, doc)
	dumped, err := codec.Dump(context.Background(), db, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, err := scenario.CanonicalJSON(doc)
	if err != nil {
		t.Fatal(err)
	}
	after, err := scenario.CanonicalJSON(dumped)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("load/dump changed the baseline:\nbefore=%s\nafter=%s", before, after)
	}
	minimal := loadScenario(t, "minimal.v1.json")
	if err := codec.Validate(context.Background(), minimal); err != nil {
		t.Fatal(err)
	}
	bad := doc
	bad.State = []byte(`{"customers":[],"products":[],"events":[],"idempotency_keys":[],"extra":true}`)
	if err := codec.Validate(context.Background(), bad); err == nil {
		t.Fatal("unknown state field accepted")
	}
}

func TestCompiledOpenAPIContractIsValid(t *testing.T) {
	resource := NewResource()
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for path, item := range spec.Paths.Map() {
		for method, operation := range item.Operations() {
			if operation.OperationID == "" {
				t.Fatalf("%s %s has no operationId", method, path)
			}
			seen[operation.OperationID] = method + " " + path
		}
	}
	if len(seen) != 21 {
		t.Fatalf("operations = %d %v", len(seen), seen)
	}
	desc := resource.Descriptor()
	if desc.ID != "stripe" || desc.DisplayName != "Stripe" || desc.Version != APIVersion {
		t.Fatalf("descriptor = %+v", desc)
	}
	if desc.OpenAPIDigest != scenario.Digest(resource.Contract().OpenAPIJSON) {
		t.Fatal("descriptor digest does not match the contract")
	}
	if len(desc.ProviderHosts) != 2 || desc.ProviderHosts[0] != "api.stripe.com" || desc.ProviderHosts[1] != "files.stripe.com" {
		t.Fatalf("hosts = %v", desc.ProviderHosts)
	}
}

func TestAuthenticationMatchesStripe(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")), &testIDs{})
	missing := request(t, handler, http.MethodGet, "/v1/events", "", "")
	if missing.Code != http.StatusUnauthorized || missing.Header().Get("Request-Id") == "" {
		t.Fatalf("missing auth = %d %s", missing.Code, missing.Body.String())
	}
	var body generated.Error
	decodeJSON(t, missing, &body)
	if body.Error.Message != missingKeyMessage || body.Error.Type != generated.InvalidRequestError {
		t.Fatalf("missing key body = %+v", body.Error)
	}
	bad := request(t, handler, http.MethodGet, "/v1/customers", "", "sk_test_12345")
	decodeJSON(t, bad, &body)
	if bad.Code != 401 || body.Error.Message != "Invalid API Key provided: sk_test_*2345" {
		t.Fatalf("bad key = %d %+v", bad.Code, body.Error)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/events", nil)
	req.SetBasicAuth(testToken, "ignored")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("basic auth = %d %s", rec.Code, rec.Body.String())
	}
	lower := httptest.NewRequest(http.MethodGet, "/v1/events", nil)
	lower.Header.Set("Authorization", "bearer "+testToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, lower)
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer case = %d %s", rec.Code, rec.Body.String())
	}
}

func TestCustomerWriteEmitsEventAndPaginates(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")), &testIDs{})
	created := request(t, handler, http.MethodPost, "/v1/customers", "email=a%40b.example&name=Ada&metadata[source]=harness", testToken)
	if created.Code != http.StatusOK || created.Header().Get("Request-Id") == "" || created.Header().Get("Stripe-Version") != APIVersion {
		t.Fatalf("create = %d %s", created.Code, created.Body.String())
	}
	var customer generated.Customer
	decodeJSON(t, created, &customer)
	if !regexp.MustCompile(`^cus_[A-Za-z0-9]{14}$`).MatchString(customer.Id) || customer.Email == nil || *customer.Email != "a@b.example" || customer.Metadata["source"] != "harness" || customer.Livemode || customer.Balance != 0 || customer.TaxExempt != generated.None || customer.Created != testNow.Unix() {
		t.Fatalf("customer = %+v", customer)
	}
	if !regexp.MustCompile(`^[A-Z0-9]{8}$`).MatchString(customer.InvoicePrefix) {
		t.Fatalf("invoice prefix %q", customer.InvoicePrefix)
	}
	got := request(t, handler, http.MethodGet, "/v1/customers/"+customer.Id, "", testToken)
	var again generated.Customer
	decodeJSON(t, got, &again)
	if again.Id != customer.Id || again.Name == nil || *again.Name != "Ada" {
		t.Fatalf("read = %+v", again)
	}
	events := request(t, handler, http.MethodGet, "/v1/events?limit=1", "", testToken)
	var list generated.EventList
	decodeJSON(t, events, &list)
	if len(list.Data) != 1 || list.HasMore || list.Data[0].Type != "customer.created" || list.Url != "/v1/events" {
		t.Fatalf("events = %+v", list)
	}
	var snapshot generated.Customer
	if err := json.Unmarshal(list.Data[0].Data.Object, &snapshot); err != nil || snapshot.Id != customer.Id {
		t.Fatalf("event object = %s", list.Data[0].Data.Object)
	}
	if list.Data[0].Request.Id == nil || !strings.HasPrefix(*list.Data[0].Request.Id, "req_") || list.Data[0].Request.IdempotencyKey != nil || list.Data[0].PendingWebhooks != 0 || list.Data[0].ApiVersion != APIVersion {
		t.Fatalf("event request = %+v", list.Data[0])
	}
	filtered := request(t, handler, http.MethodGet, "/v1/events?type=customer.*&created[gte]="+fmt.Sprint(customer.Created), "", testToken)
	decodeJSON(t, filtered, &list)
	if len(list.Data) != 1 || list.Data[0].Type != "customer.created" {
		t.Fatalf("filtered = %+v", list)
	}
	second := request(t, handler, http.MethodPost, "/v1/customers", "email=b%40b.example&name=Bea", testToken)
	var other generated.Customer
	decodeJSON(t, second, &other)
	page := request(t, handler, http.MethodGet, "/v1/customers?limit=1", "", testToken)
	var customers generated.CustomerList
	decodeJSON(t, page, &customers)
	if len(customers.Data) != 1 || !customers.HasMore || customers.Data[0].Id != other.Id {
		t.Fatalf("first page = %+v", customers)
	}
	next := request(t, handler, http.MethodGet, "/v1/customers?limit=1&starting_after="+customers.Data[0].Id, "", testToken)
	decodeJSON(t, next, &customers)
	if len(customers.Data) != 1 || customers.HasMore || customers.Data[0].Id != customer.Id {
		t.Fatalf("second page = %+v", customers)
	}
	unknown := request(t, handler, http.MethodPost, "/v1/customers", "phone=555", testToken)
	if unknown.Code != 400 || !strings.Contains(unknown.Body.String(), "Received unknown parameter: phone") {
		t.Fatalf("unknown = %d %s", unknown.Code, unknown.Body.String())
	}
	badLimit := request(t, handler, http.MethodGet, "/v1/events?limit=101", "", testToken)
	if badLimit.Code != 400 || !strings.Contains(badLimit.Body.String(), "Invalid limit") {
		t.Fatalf("limit = %d %s", badLimit.Code, badLimit.Body.String())
	}
	missingCursor := request(t, handler, http.MethodGet, "/v1/events?starting_after=evt_missing", "", testToken)
	if missingCursor.Code != 400 || !strings.Contains(missingCursor.Body.String(), "resource_missing") {
		t.Fatalf("cursor = %d %s", missingCursor.Code, missingCursor.Body.String())
	}
}

func TestUpdateDeleteIdempotencyAndProductFilter(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")), &testIDs{})
	created := request(t, handler, http.MethodPost, "/v1/customers", "email=a%40b.example&name=Ada&description=Buyer", testToken)
	var customer generated.Customer
	decodeJSON(t, created, &customer)
	updated := request(t, handler, http.MethodPost, "/v1/customers/"+customer.Id, "description=Owner&metadata[source]=harness", testToken)
	var after generated.Customer
	decodeJSON(t, updated, &after)
	if after.Description == nil || *after.Description != "Owner" || after.Metadata["source"] != "harness" {
		t.Fatalf("updated = %+v", after)
	}
	events := request(t, handler, http.MethodGet, "/v1/events?type=customer.updated&limit=1", "", testToken)
	var list generated.EventList
	decodeJSON(t, events, &list)
	if len(list.Data) != 1 || list.Data[0].Data.PreviousAttributes == nil {
		t.Fatalf("update event = %+v", list)
	}
	var prev map[string]any
	if err := json.Unmarshal(*list.Data[0].Data.PreviousAttributes, &prev); err != nil {
		t.Fatal(err)
	}
	if prev["description"] != "Buyer" || prev["metadata"].(map[string]any)["source"] != nil {
		t.Fatalf("previous = %#v", prev)
	}
	deleted := request(t, handler, http.MethodDelete, "/v1/customers/"+customer.Id, "", testToken)
	var gone generated.DeletedCustomer
	decodeJSON(t, deleted, &gone)
	if !bool(gone.Deleted) || gone.Id != customer.Id {
		t.Fatalf("deleted = %+v", gone)
	}
	read := request(t, handler, http.MethodGet, "/v1/customers/"+customer.Id, "", testToken)
	var marker map[string]any
	decodeJSON(t, read, &marker)
	if marker["deleted"] != true || len(marker) != 3 {
		t.Fatalf("deleted read = %#v", marker)
	}
	again := request(t, handler, http.MethodDelete, "/v1/customers/"+customer.Id, "", testToken)
	if again.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d %s", again.Code, again.Body.String())
	}
	listed := request(t, handler, http.MethodGet, "/v1/customers", "", testToken)
	var customers generated.CustomerList
	decodeJSON(t, listed, &customers)
	if len(customers.Data) != 0 {
		t.Fatalf("deleted customer still listed: %+v", customers.Data)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/products", strings.NewReader("name=Pro+plan"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Idempotency-Key", "create-pro")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("product = %d %s", rec.Code, rec.Body.String())
	}
	var product generated.Product
	decodeJSON(t, rec, &product)
	replayReq := httptest.NewRequest(http.MethodPost, "/v1/products", strings.NewReader("name=Pro+plan"))
	replayReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	replayReq.Header.Set("Authorization", "Bearer "+testToken)
	replayReq.Header.Set("Idempotency-Key", "create-pro")
	replay := httptest.NewRecorder()
	handler.ServeHTTP(replay, replayReq)
	var replayed generated.Product
	decodeJSON(t, replay, &replayed)
	if replayed.Id != product.Id {
		t.Fatalf("replay id = %s want %s", replayed.Id, product.Id)
	}
	events = request(t, handler, http.MethodGet, "/v1/events?type=product.created", "", testToken)
	decodeJSON(t, events, &list)
	if len(list.Data) != 1 {
		t.Fatalf("replay emitted %d product events", len(list.Data))
	}
	clash := httptest.NewRequest(http.MethodPost, "/v1/products", strings.NewReader("name=Other"))
	clash.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	clash.Header.Set("Authorization", "Bearer "+testToken)
	clash.Header.Set("Idempotency-Key", "create-pro")
	clashRec := httptest.NewRecorder()
	handler.ServeHTTP(clashRec, clash)
	if clashRec.Code != 400 || !strings.Contains(clashRec.Body.String(), "idempotency_error") {
		t.Fatalf("clash = %d %s", clashRec.Code, clashRec.Body.String())
	}
	inactive := request(t, handler, http.MethodPost, "/v1/products", "name=Old&active=false", testToken)
	if inactive.Code != 200 {
		t.Fatalf("inactive = %d %s", inactive.Code, inactive.Body.String())
	}
	active := request(t, handler, http.MethodGet, "/v1/products?active=true", "", testToken)
	var products generated.ProductList
	decodeJSON(t, active, &products)
	if len(products.Data) != 1 || products.Data[0].Id != product.Id || products.Data[0].Type != generated.Service {
		t.Fatalf("active products = %+v", products.Data)
	}
	both := request(t, handler, http.MethodGet, "/v1/events?type=customer.created&types[]=product.created", "", testToken)
	if both.Code != 400 {
		t.Fatalf("type and types = %d %s", both.Code, both.Body.String())
	}
}

func TestAcmeListsNewestFirstAndHidesOldEvents(t *testing.T) {
	db := openTestDB(t, loadScenario(t, "acme-billing.v1.json"))
	handler := newTestHandler(t, db, &testIDs{})
	rec := request(t, handler, http.MethodGet, "/v1/events?limit=2", "", testToken)
	var list generated.EventList
	decodeJSON(t, rec, &list)
	if !list.HasMore || len(list.Data) != 2 || list.Data[0].Id != "evt_G7h8I9j0K1l2M3n4O5p6Q7r8" || list.Data[1].Id != "evt_F6g7H8i9J0k1L2m3N4o5P6q7" {
		t.Fatalf("newest = %+v", list.Data)
	}
	mail := request(t, handler, http.MethodGet, "/v1/customers?email=dana@northwind.example", "", testToken)
	var customers generated.CustomerList
	decodeJSON(t, mail, &customers)
	if len(customers.Data) != 1 || customers.Data[0].Id != "cus_Nw8kQ2mP9aL4xR" {
		t.Fatalf("email filter = %+v", customers.Data)
	}
	caseFold := request(t, handler, http.MethodGet, "/v1/customers?email=Dana@northwind.example", "", testToken)
	decodeJSON(t, caseFold, &customers)
	if len(customers.Data) != 0 {
		t.Fatalf("email is case-insensitive: %+v", customers.Data)
	}
	if _, err := db.Exec(`INSERT INTO events (id, seq, type, created, api_version, request_id, idempotency_key, delivery_success, pending_webhooks, data_object, previous_attributes)
		VALUES ('evt_Old0000000000000000000001', 99, 'customer.created', ?, '2026-09-30.endive', 'req_OldRequest0001', NULL, 1, 0, '{"id":"cus_Nw8kQ2mP9aL4xR","object":"customer"}', NULL)`, testNow.Add(-31*24*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	hidden := request(t, handler, http.MethodGet, "/v1/events/evt_Old0000000000000000000001", "", testToken)
	if hidden.Code != http.StatusNotFound {
		t.Fatalf("old event = %d %s", hidden.Code, hidden.Body.String())
	}
	listed := request(t, handler, http.MethodGet, "/v1/events?limit=100", "", testToken)
	decodeJSON(t, listed, &list)
	if len(list.Data) != 7 {
		t.Fatalf("visible events = %d", len(list.Data))
	}
	pending := request(t, handler, http.MethodGet, "/v1/events?delivery_success=false", "", testToken)
	decodeJSON(t, pending, &list)
	if len(list.Data) != 0 {
		t.Fatalf("pending events = %d", len(list.Data))
	}
}

func TestServersDoNotShareState(t *testing.T) {
	left := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")), &testIDs{})
	right := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")), &testIDs{})
	request(t, left, http.MethodPost, "/v1/customers", "email=a%40b.example", testToken)
	rec := request(t, right, http.MethodGet, "/v1/customers", "", testToken)
	var customers generated.CustomerList
	decodeJSON(t, rec, &customers)
	if len(customers.Data) != 0 {
		t.Fatalf("shared state: %+v", customers.Data)
	}
}
