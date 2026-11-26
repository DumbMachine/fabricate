package googlecalendar

import (
	"context"
	"database/sql"
	"encoding/base64"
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
	"github.com/dumbmachine/fabricate/resources/googlecalendar/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const testToken = "fab_googlecalendar_test_token"

const (
	primaryID  = "ops@acme.example"
	onCallID   = "c_4e8b2a91d0c64f17@group.calendar.google.com"
	callsID    = "c_91ab33e0c5d8472f@group.calendar.google.com"
	holidayID  = "c_b70d6e15a2f948c3@group.calendar.google.com"
	focusID    = "c_0a1b2c3d4e5f6789@group.calendar.google.com"
	sprintID   = "evt00000000000000000000001"
	offsiteID  = "evt00000000000000000000002"
	vendorID   = "evt00000000000000000000003"
	onCallEvt  = "evt00000000000000000000004"
	incidentID = "evt00000000000000000000005"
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

func testClock() httpresource.FixedClock {
	return httpresource.FixedClock{Time: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)}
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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "googlecalendar.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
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
		DB: db, Clock: testClock(), IDs: ids, Secrets: testSecrets{"token": testToken},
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

func decodeJSON[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %d %s: %v", recorder.Code, recorder.Body.String(), err)
	}
	return out
}

func TestAcmeScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "acme-team.v1.json")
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
	again, err := scenario.CanonicalJSON(doc)
	if err != nil || string(again) != string(before) {
		t.Fatal("canonical digest is not stable")
	}
	var state fixtureState
	if err := json.Unmarshal(dumped.State, &state); err != nil {
		t.Fatal(err)
	}
	if state.User.Email != primaryID || len(state.Calendars) != 5 || len(state.Events) != 9 {
		t.Fatalf("user=%s calendars=%d events=%d", state.User.Email, len(state.Calendars), len(state.Events))
	}
	owners, readers, cancelled := 0, 0, 0
	for _, calendar := range state.Calendars {
		if calendar.AccessRole == "owner" {
			owners++
		}
		if calendar.AccessRole == "reader" {
			readers++
		}
	}
	for _, event := range state.Events {
		if event.Status == "cancelled" {
			cancelled++
		}
		if event.Updated >= "2026-09-01T00:00:00.000Z" {
			t.Fatalf("event %s updated %s is not before the scenario now", event.ID, event.Updated)
		}
	}
	if owners != 4 || readers != 1 || cancelled != 1 {
		t.Fatalf("owners=%d readers=%d cancelled=%d", owners, readers, cancelled)
	}
}

func TestMinimalScenarioDumpsEmptySlices(t *testing.T) {
	doc := loadScenario(t, "minimal.v1.json")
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
		t.Fatalf("load/dump changed minimal:\nbefore=%s\nafter=%s", before, after)
	}
	if !strings.Contains(string(dumped.State), `"events":[]`) || strings.Contains(string(dumped.State), `"events":null`) {
		t.Fatalf("empty events were not dumped as []: %s", dumped.State)
	}
}

func TestUnknownScenarioFieldsRejected(t *testing.T) {
	codec := scenarioCodec{}
	base := loadScenario(t, "minimal.v1.json")
	cases := []string{
		`{"user":{"email":"ops@acme.example","displayName":"Riley Chen"},"calendars":[],"events":[],"extra":true}`,
		`{"user":{"email":"ops@acme.example","displayName":"Riley Chen","photo":"x"},"calendars":[],"events":[]}`,
	}
	for _, state := range cases {
		doc := base
		doc.State = []byte(state)
		if err := codec.Validate(context.Background(), doc); err == nil {
			t.Fatalf("expected unknown field to fail: %s", state)
		}
	}
	doc := base
	doc.ResourceVersion = "v1"
	if err := codec.Validate(context.Background(), doc); err == nil {
		t.Fatal("expected wrong resource version to fail")
	}
}

func TestLiveMutationDoesNotChangeBaseline(t *testing.T) {
	doc := loadScenario(t, "acme-team.v1.json")
	baseline := openTestDB(t, doc)
	live := openTestDB(t, doc)
	handler := newTestHandler(t, live, &testIDs{})
	created := request(t, handler, http.MethodPost, "/calendar/v3/calendars/primary/events",
		`{"summary":"Live only","start":{"dateTime":"2026-11-08T15:00:00Z"},"end":{"dateTime":"2026-11-08T15:30:00Z"}}`, testToken)
	if created.Code != http.StatusOK {
		t.Fatalf("insert = %d %s", created.Code, created.Body.String())
	}
	codec := scenarioCodec{}
	dumpedBase, err := codec.Dump(context.Background(), baseline, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(doc)
	after, _ := scenario.CanonicalJSON(dumpedBase)
	if string(before) != string(after) {
		t.Fatal("baseline changed after a live insert")
	}
	dumpedLive, err := codec.Dump(context.Background(), live, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	liveJSON, _ := scenario.CanonicalJSON(dumpedLive)
	if string(liveJSON) == string(before) {
		t.Fatal("live dump did not observe the insert")
	}
}

func TestCompiledOpenAPIContractIsValid(t *testing.T) {
	resource := NewResource()
	spec, err := generated.GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatalf("compiled OpenAPI is invalid: %v", err)
	}
	seen := map[string]string{}
	for path, item := range spec.Paths.Map() {
		if !strings.HasPrefix(path, "/calendar/v3/") {
			t.Fatalf("path %s is not a public Calendar path", path)
		}
		for method, operation := range item.Operations() {
			if operation.OperationID == "" {
				t.Fatalf("%s %s has no operationId", method, path)
			}
			seen[operation.OperationID] = method + " " + path
		}
	}
	compiled := []string{
		"CalendarCalendarListList",
		"CalendarCalendarsGet",
		"CalendarEventsList",
		"CalendarEventsGet",
		"CalendarEventsInsert",
		"CalendarEventsPatch",
		"CalendarEventsDelete",
	}
	if len(seen) != len(compiled) {
		t.Fatalf("compiled operation count = %d, want %d (%v)", len(seen), len(compiled), seen)
	}
	source, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"calendar.calendarList.list",
		"calendar.calendars.get",
		"calendar.events.list",
		"calendar.events.get",
		"calendar.events.insert",
		"calendar.events.patch",
		"calendar.events.delete",
	} {
		if !strings.Contains(string(source), "operationId: "+id) {
			t.Fatalf("openapi.yaml missing operationId %s", id)
		}
	}
	descriptor := resource.Descriptor()
	if descriptor.ID != "googlecalendar" || descriptor.DisplayName != "Google Calendar" || descriptor.Version != "v3" {
		t.Fatalf("descriptor = %+v", descriptor)
	}
	if len(descriptor.ProviderHosts) != 1 || descriptor.ProviderHosts[0] != "www.googleapis.com" {
		t.Fatalf("hosts = %v", descriptor.ProviderHosts)
	}
	if descriptor.HostPrefixes["www.googleapis.com"] != "/calendar/" {
		t.Fatalf("host prefixes = %v", descriptor.HostPrefixes)
	}
	if len(descriptor.ProxyRoutes) != 1 || descriptor.ProxyRoutes[0].Host != "oauth2.googleapis.com" || !descriptor.ProxyRoutes[0].OAuthToken {
		t.Fatalf("proxy routes = %+v", descriptor.ProxyRoutes)
	}
	if got, want := descriptor.OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
	docs, err := resource.ScenarioDocuments()
	if err != nil {
		t.Fatal(err)
	}
	if got := scenario.IDs(docs); len(got) != 3 || got[0] != "googlecalendar.acme-team.v1" || got[1] != "googlecalendar.minimal.v1" || got[2] != "googlecalendar.nextdim-sales.v1" {
		t.Fatalf("scenario ids = %v", got)
	}
}

func TestAuthAndPrimaryCalendar(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-team.v1.json")), &testIDs{})
	missing := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary", "", "")
	if missing.Code != http.StatusUnauthorized || !strings.Contains(missing.Body.String(), `"status":"UNAUTHENTICATED"`) || !strings.Contains(missing.Body.String(), `"reason":"authError"`) {
		t.Fatalf("missing token = %d %s", missing.Code, missing.Body.String())
	}
	wrong := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary", "", "nope")
	if wrong.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token = %d %s", wrong.Code, wrong.Body.String())
	}
	query := httptest.NewRequest(http.MethodGet, "/calendar/v3/calendars/primary?access_token="+testToken, nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, query)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"id":"`+primaryID+`"`) {
		t.Fatalf("access_token = %d %s", recorder.Code, recorder.Body.String())
	}
	lower := httptest.NewRequest(http.MethodGet, "/calendar/v3/calendars/primary", nil)
	lower.Header.Set("Authorization", "bearer "+testToken)
	lowerRec := httptest.NewRecorder()
	handler.ServeHTTP(lowerRec, lower)
	if lowerRec.Code != http.StatusOK {
		t.Fatalf("lowercase bearer = %d %s", lowerRec.Code, lowerRec.Body.String())
	}
	got := request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary", "", testToken)
	if got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"summary":"`+primaryID+`"`) || strings.Contains(got.Body.String(), `"dataOwner"`) {
		t.Fatalf("primary = %d %s", got.Code, got.Body.String())
	}
	secondary := request(t, handler, http.MethodGet, "/calendar/v3/calendars/"+onCallID, "", testToken)
	if secondary.Code != http.StatusOK || !strings.Contains(secondary.Body.String(), `"dataOwner":"`+primaryID+`"`) {
		t.Fatalf("secondary = %d %s", secondary.Code, secondary.Body.String())
	}
	unknown := request(t, handler, http.MethodGet, "/calendar/v3/calendars/missing@acme.example", "", testToken)
	if unknown.Code != http.StatusNotFound || !strings.Contains(unknown.Body.String(), `"reason":"notFound"`) || strings.Contains(unknown.Body.String(), `"status"`) {
		t.Fatalf("missing calendar = %d %s", unknown.Code, unknown.Body.String())
	}
}

func TestPrimaryCalendarSummaryIsTheOwnerEmail(t *testing.T) {
	for _, name := range []string{"acme-team.v1.json", "minimal.v1.json"} {
		handler := newTestHandler(t, openTestDB(t, loadScenario(t, name)), &testIDs{})
		got := decodeJSON[generated.Calendar](t, request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary", "", testToken))
		if got.Summary == nil || *got.Summary != primaryID || got.Id == nil || *got.Id != primaryID {
			t.Fatalf("%s calendars.get summary = %+v", name, got.Summary)
		}
		listed := decodeJSON[generated.CalendarList](t, request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList", "", testToken))
		if listed.Items == nil || len(*listed.Items) == 0 || (*listed.Items)[0].Summary == nil || *(*listed.Items)[0].Summary != primaryID || (*listed.Items)[0].Primary == nil || !*(*listed.Items)[0].Primary {
			t.Fatalf("%s calendarList primary = %s", name, request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList", "", testToken).Body.String())
		}
		events := decodeJSON[generated.Events](t, request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events", "", testToken))
		if events.Summary == nil || *events.Summary != primaryID {
			t.Fatalf("%s events.list summary = %+v", name, events.Summary)
		}
	}
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-team.v1.json")), &testIDs{})
	event := decodeJSON[generated.Event](t, request(t, handler, http.MethodGet, "/calendar/v3/calendars/primary/events/"+sprintID, "", testToken))
	if event.Organizer == nil || event.Organizer.DisplayName == nil || *event.Organizer.DisplayName != "Riley Chen" || event.Organizer.Email == nil || *event.Organizer.Email != primaryID {
		t.Fatalf("organizer = %+v", event.Organizer)
	}
	if event.Creator == nil || event.Creator.DisplayName == nil || *event.Creator.DisplayName != "Riley Chen" {
		t.Fatalf("creator = %+v", event.Creator)
	}
	secondary := decodeJSON[generated.Event](t, request(t, handler, http.MethodGet, "/calendar/v3/calendars/"+onCallID+"/events/"+onCallEvt, "", testToken))
	if secondary.Organizer == nil || secondary.Organizer.DisplayName == nil || *secondary.Organizer.DisplayName != "Engineering on-call" {
		t.Fatalf("secondary organizer = %+v", secondary.Organizer)
	}
}

func TestInsertPatchDeleteRoundTrip(t *testing.T) {
	db := openTestDB(t, loadScenario(t, "acme-team.v1.json"))
	ids := &testIDs{}
	handler := newTestHandler(t, db, ids)
	created := request(t, handler, http.MethodPost, "/calendar/v3/calendars/"+onCallID+"/events",
		`{"summary":"Conformance page","start":{"dateTime":"2026-11-08T18:00:00Z"},"end":{"dateTime":"2026-11-08T18:30:00Z"}}`, testToken)
	if created.Code != http.StatusOK {
		t.Fatalf("insert = %d %s", created.Code, created.Body.String())
	}
	event := decodeJSON[generated.Event](t, created)
	if event.Id == nil || *event.Id != newEventID("event-0001") || event.Status == nil || *event.Status != "confirmed" {
		t.Fatalf("created event = %s", created.Body.String())
	}
	if event.Updated == nil || *event.Updated != "2026-11-08T12:00:00.000Z" || event.ICalUID == nil || *event.ICalUID != *event.Id+"@google.com" {
		t.Fatalf("timestamps or iCalUID = %s", created.Body.String())
	}
	if event.Organizer == nil || event.Organizer.Email == nil || *event.Organizer.Email != onCallID || event.Organizer.Self == nil || !*event.Organizer.Self {
		t.Fatalf("organizer = %s", created.Body.String())
	}
	if event.HtmlLink == nil || !strings.Contains(*event.HtmlLink, "eid=") {
		t.Fatalf("htmlLink = %s", created.Body.String())
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(*event.HtmlLink, "https://www.google.com/calendar/event?eid="))
	if err != nil || string(raw) != *event.Id+" "+onCallID {
		t.Fatalf("htmlLink payload = %q err=%v", raw, err)
	}
	listed := request(t, handler, http.MethodGet, "/calendar/v3/calendars/"+onCallID+"/events?updatedMin=2020-01-01T00:00:00Z&orderBy=updated&singleEvents=true&showDeleted=false", "", testToken)
	if listed.Code != http.StatusOK {
		t.Fatalf("list = %d %s", listed.Code, listed.Body.String())
	}
	page := decodeJSON[generated.Events](t, listed)
	if page.Items == nil || len(*page.Items) != 3 || *(*page.Items)[2].Id != *event.Id {
		t.Fatalf("updated order = %s", listed.Body.String())
	}
	patched := request(t, handler, http.MethodPatch, "/calendar/v3/calendars/"+onCallID+"/events/"+*event.Id,
		`{"summary":"Conformance page moved","start":{"dateTime":"2026-11-08T19:00:00Z"},"end":{"dateTime":"2026-11-08T19:30:00Z"}}`, testToken)
	if patched.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", patched.Code, patched.Body.String())
	}
	after := decodeJSON[generated.Event](t, patched)
	if after.Sequence == nil || *after.Sequence != 1 || after.Summary == nil || *after.Summary != "Conformance page moved" {
		t.Fatalf("patched = %s", patched.Body.String())
	}
	summaryOnly := request(t, handler, http.MethodPatch, "/calendar/v3/calendars/"+onCallID+"/events/"+*event.Id, `{"summary":"Conformance page renamed"}`, testToken)
	renamed := decodeJSON[generated.Event](t, summaryOnly)
	if summaryOnly.Code != http.StatusOK || renamed.Sequence == nil || *renamed.Sequence != 1 {
		t.Fatalf("summary patch = %d %s", summaryOnly.Code, summaryOnly.Body.String())
	}
	deleted := request(t, handler, http.MethodDelete, "/calendar/v3/calendars/"+onCallID+"/events/"+*event.Id, "", testToken)
	if deleted.Code != http.StatusNoContent || deleted.Body.Len() != 0 {
		t.Fatalf("delete = %d %s", deleted.Code, deleted.Body.String())
	}
	got := request(t, handler, http.MethodGet, "/calendar/v3/calendars/"+onCallID+"/events/"+*event.Id, "", testToken)
	cancelled := decodeJSON[generated.Event](t, got)
	if got.Code != http.StatusOK || cancelled.Status == nil || *cancelled.Status != "cancelled" || cancelled.Summary == nil || *cancelled.Summary != "Conformance page renamed" {
		t.Fatalf("cancelled get = %d %s", got.Code, got.Body.String())
	}
	again := request(t, handler, http.MethodDelete, "/calendar/v3/calendars/"+onCallID+"/events/"+*event.Id, "", testToken)
	if again.Code != http.StatusGone || !strings.Contains(again.Body.String(), "Resource has been deleted") {
		t.Fatalf("second delete = %d %s", again.Code, again.Body.String())
	}
}

func TestInsertValidation(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "minimal.v1.json")), &testIDs{})
	cases := []struct {
		body   string
		status int
		want   string
	}{
		{`{"summary":"No end","start":{"dateTime":"2026-11-08T15:00:00Z"}}`, http.StatusBadRequest, "Missing end time."},
		{`{"summary":"Backwards","start":{"dateTime":"2026-11-08T16:00:00Z"},"end":{"dateTime":"2026-11-08T15:00:00Z"}}`, http.StatusBadRequest, "The specified time range is empty."},
		{`{"id":"NOPE1","summary":"Bad id","start":{"dateTime":"2026-11-08T15:00:00Z"},"end":{"dateTime":"2026-11-08T16:00:00Z"}}`, http.StatusBadRequest, "Invalid resource id value."},
	}
	for _, tc := range cases {
		response := request(t, handler, http.MethodPost, "/calendar/v3/calendars/primary/events", tc.body, testToken)
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.want) {
			t.Fatalf("body %s = %d %s", tc.body, response.Code, response.Body.String())
		}
	}
	first := request(t, handler, http.MethodPost, "/calendar/v3/calendars/primary/events",
		`{"id":"abcde","summary":"Custom id","start":{"dateTime":"2026-11-08T15:00:00Z"},"end":{"dateTime":"2026-11-08T16:00:00Z"}}`, testToken)
	if first.Code != http.StatusOK || !strings.Contains(first.Body.String(), `"id":"abcde"`) {
		t.Fatalf("custom id = %d %s", first.Code, first.Body.String())
	}
	dup := request(t, handler, http.MethodPost, "/calendar/v3/calendars/primary/events",
		`{"id":"abcde","summary":"Again","start":{"dateTime":"2026-11-08T17:00:00Z"},"end":{"dateTime":"2026-11-08T18:00:00Z"}}`, testToken)
	if dup.Code != http.StatusConflict || !strings.Contains(dup.Body.String(), "The requested identifier already exists.") {
		t.Fatalf("duplicate = %d %s", dup.Code, dup.Body.String())
	}
	forbidden := request(t, newTestHandler(t, openTestDB(t, loadScenario(t, "acme-team.v1.json")), &testIDs{}), http.MethodPost,
		"/calendar/v3/calendars/"+holidayID+"/events",
		`{"summary":"Nope","start":{"dateTime":"2026-11-08T15:00:00Z"},"end":{"dateTime":"2026-11-08T16:00:00Z"}}`, testToken)
	if forbidden.Code != http.StatusForbidden || !strings.Contains(forbidden.Body.String(), "writer access") {
		t.Fatalf("reader insert = %d %s", forbidden.Code, forbidden.Body.String())
	}
}

func TestCalendarListFiltersAndPages(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-team.v1.json")), &testIDs{})
	listed := request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList", "", testToken)
	page := decodeJSON[generated.CalendarList](t, listed)
	if listed.Code != http.StatusOK || page.Items == nil || len(*page.Items) != 4 {
		t.Fatalf("list = %d %s", listed.Code, listed.Body.String())
	}
	ids := entryIDs(*page.Items)
	if ids[0] != primaryID || !containsAll(ids, callsID, onCallID, holidayID) || contains(ids, focusID) {
		t.Fatalf("default entries = %v", ids)
	}
	hidden := request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList?showHidden=true", "", testToken)
	hiddenPage := decodeJSON[generated.CalendarList](t, hidden)
	if hidden.Code != http.StatusOK || len(*hiddenPage.Items) != 5 || !contains(entryIDs(*hiddenPage.Items), focusID) {
		t.Fatalf("showHidden = %d %s", hidden.Code, hidden.Body.String())
	}
	owners := request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList?minAccessRole=owner&showHidden=true", "", testToken)
	ownerPage := decodeJSON[generated.CalendarList](t, owners)
	ownerIDs := entryIDs(*ownerPage.Items)
	if owners.Code != http.StatusOK || contains(ownerIDs, holidayID) || len(ownerIDs) != 4 {
		t.Fatalf("owners = %v %s", ownerIDs, owners.Body.String())
	}
	first := request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList?maxResults=1", "", testToken)
	firstPage := decodeJSON[generated.CalendarList](t, first)
	if first.Code != http.StatusOK || firstPage.NextPageToken == nil || len(*firstPage.Items) != 1 || *(*firstPage.Items)[0].Id != primaryID {
		t.Fatalf("page 1 = %d %s", first.Code, first.Body.String())
	}
	second := request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList?maxResults=1&pageToken="+*firstPage.NextPageToken, "", testToken)
	secondPage := decodeJSON[generated.CalendarList](t, second)
	if second.Code != http.StatusOK || len(*secondPage.Items) != 1 || *(*secondPage.Items)[0].Id == primaryID {
		t.Fatalf("page 2 = %d %s", second.Code, second.Body.String())
	}
	tooSmall := request(t, handler, http.MethodGet, "/calendar/v3/users/me/calendarList?maxResults=0", "", testToken)
	if tooSmall.Code != http.StatusBadRequest {
		t.Fatalf("maxResults 0 = %d %s", tooSmall.Code, tooSmall.Body.String())
	}
}

func entryIDs(items []generated.CalendarListEntry) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if item.Id != nil {
			ids = append(ids, *item.Id)
		}
	}
	return ids
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsAll(values []string, wants ...string) bool {
	for _, want := range wants {
		if !contains(values, want) {
			return false
		}
	}
	return true
}
