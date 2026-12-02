package highlevel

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
	"github.com/dumbmachine/fabricate/resources/highlevel/generated"
	"github.com/dumbmachine/fabricate/scenario"
	_ "modernc.org/sqlite"
)

const (
	testToken  = "fab_highlevel_test_token"
	location   = "bsd7Q2mK4xVnLp9RtW3c"
	frontdesk  = "brightsmile-frontdesk.v1.json"
	apiVersion = "2021-07-28"
	calVersion = "2021-04-15" // conversations and calendars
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
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "highlevel.db")+"?_pragma=busy_timeout(5000)")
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

func newTestHandler(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	server, err := NewResource().NewServer(context.Background(), httpresource.ServerDependencies{
		DB: db, Clock: httpresource.FixedClock{Time: time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)},
		IDs: &testIDs{}, Secrets: testSecrets{"token": testToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close(context.Background()) })
	return server.Handler()
}

// call sends a request with the Version header given; "" picks the one the
// spec requires (conversations and calendars use 2021-04-15, the rest
// 2021-07-28) and "-" sends none.
func call(t *testing.T, handler http.Handler, method, path, body, version string) *httptest.ResponseRecorder {
	t.Helper()
	if version == "" {
		version = apiVersion
		if strings.HasPrefix(path, "/conversations") || strings.HasPrefix(path, "/calendars") {
			version = calVersion
		}
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+testToken)
	if version != "-" {
		req.Header.Set("Version", version)
	}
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
	for _, name := range []string{"minimal.v1.json", frontdesk} {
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

func TestScenarioRejectsBrokenReferences(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"message in a missing conversation": func(s map[string]any) {
			s["messages"].([]any)[0].(map[string]any)["conversationId"] = "conv_nope"
		},
		"opportunity in another pipeline's stage": func(s map[string]any) {
			s["opportunities"].([]any)[0].(map[string]any)["pipelineStageId"] = "st_new_lead"
		},
	} {
		t.Run(name, func(t *testing.T) {
			doc := loadScenario(t, frontdesk)
			var state map[string]any
			_ = json.Unmarshal(doc.State, &state)
			mutate(state)
			doc.State, _ = json.Marshal(state)
			if err := (scenarioCodec{}).Validate(context.Background(), doc); err == nil {
				t.Fatal("validation passed")
			}
		})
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
	if count != 15 {
		t.Fatalf("compiled operations = %d, want 15", count)
	}
	resource := NewResource()
	if got, want := resource.Descriptor().OpenAPIDigest, scenario.Digest(resource.Contract().OpenAPIJSON); got != want {
		t.Fatalf("descriptor digest = %s, want %s", got, want)
	}
}

// HighLevel rejects a call without its Version header, or with the wrong one.
func TestVersionHeaderAndTokenAreRequired(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, frontdesk)))
	expect(t, call(t, handler, http.MethodGet, "/contacts/ctc_maya", "", "-"), http.StatusBadRequest, "Version")
	expect(t, call(t, handler, http.MethodGet, "/contacts/ctc_maya", "", "2020-01-01"), http.StatusBadRequest, "Version")
	expect(t, call(t, handler, http.MethodGet, "/calendars/events/appointments/evt_maya_cleaning", "", apiVersion), http.StatusBadRequest, "Version")
	req := httptest.NewRequest(http.MethodGet, "/contacts/ctc_maya", nil)
	req.Header.Set("Version", apiVersion)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("no token = %d %s", recorder.Code, recorder.Body.String())
	}
	expect(t, call(t, handler, http.MethodGet, "/contacts/ctc_maya", "", apiVersion), http.StatusOK, `"Maya"`)
}

// Maya texts to move Thursday's cleaning and asks about whitening. The front
// desk finds her thread and appointment, picks a free slot next week (the
// one she asked for is taken), replies, and moves the whitening inquiry on.
func TestFrontDeskReschedulesAndReplies(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, frontdesk)))

	unread := expect(t, call(t, handler, http.MethodGet, "/conversations/search?locationId="+location+"&status=unread", "", ""), http.StatusOK, `"total":2`)
	if strings.Index(unread, "conv_maya") > strings.Index(unread, "conv_aisha") {
		t.Fatalf("unread conversations are not newest first: %s", unread)
	}
	expect(t, call(t, handler, http.MethodPost, "/contacts/search", `{"locationId":"`+location+`","query":"maya","pageLimit":10}`, ""), http.StatusOK, `"id":"ctc_maya"`, `"total":1`)
	expect(t, call(t, handler, http.MethodPost, "/contacts/search", `{"locationId":"`+location+`","filters":[{"field":"tags","operator":"eq","value":"invisalign"}]}`, ""), http.StatusOK, `"ctc_aisha"`, `"total":1`)

	thread := expect(t, call(t, handler, http.MethodGet, "/conversations/conv_maya/messages", "", ""), http.StatusOK, "Tuesday morning")
	var page struct {
		Messages []struct{ ID string } `json:"messages"`
	}
	_ = json.Unmarshal([]byte(thread), &page)
	if len(page.Messages) != 2 || page.Messages[0].ID != "msg_maya_2" {
		t.Fatalf("messages are not newest first: %s", thread)
	}

	// Next week on the hygiene calendar: Tuesday 10:00 (16:00Z) is Luis's.
	week := fmt.Sprintf("/calendars/events?locationId=%s&calendarId=cal_hygiene&startTime=%d&endTime=%d", location,
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC).UnixMilli(), time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC).UnixMilli())
	expect(t, call(t, handler, http.MethodGet, week, "", ""), http.StatusOK, "evt_luis_cleaning")
	expect(t, call(t, handler, http.MethodPut, "/calendars/events/appointments/evt_maya_cleaning",
		`{"startTime":"2026-12-08T16:00:00Z","endTime":"2026-12-08T17:00:00Z"}`, ""), http.StatusBadRequest, "no longer available")
	expect(t, call(t, handler, http.MethodPut, "/calendars/events/appointments/evt_maya_cleaning",
		`{"startTime":"2026-12-08T17:00:00Z","endTime":"2026-12-08T18:00:00Z"}`, ""), http.StatusOK, `"startTime":"2026-12-08T17:00:00Z"`)
	expect(t, call(t, handler, http.MethodGet, "/calendars/events/appointments/evt_maya_cleaning", "", ""), http.StatusOK, `"2026-12-08T17:00:00Z"`)

	expect(t, call(t, handler, http.MethodPost, "/conversations/messages",
		`{"type":"SMS","contactId":"ctc_maya","message":"Hi Maya, you're moved to Tue Dec 8 at 11:00 AM. Whitening is $450; we can do it the same visit."}`, ""),
		http.StatusOK, `"conversationId":"conv_maya"`, `"messageId"`)
	expect(t, call(t, handler, http.MethodGet, "/conversations/conv_maya", "", ""), http.StatusOK, `"unreadCount":0`, `"lastMessageDirection":"outbound"`)

	pipelines := expect(t, call(t, handler, http.MethodGet, "/opportunities/pipelines?locationId="+location, "", ""), http.StatusOK, "st_consult")
	_ = pipelines
	expect(t, call(t, handler, http.MethodGet, "/opportunities/search?location_id="+location+"&contact_id=ctc_maya", "", ""), http.StatusOK, "opp_maya_whitening")
	expect(t, call(t, handler, http.MethodPut, "/opportunities/opp_maya_whitening", `{"pipelineStageId":"st_new_lead"}`, ""), http.StatusBadRequest, "does not belong")
	expect(t, call(t, handler, http.MethodPut, "/opportunities/opp_maya_whitening", `{"pipelineStageId":"st_consult"}`, ""), http.StatusOK, `"pipelineStageId":"st_consult"`)
	expect(t, call(t, handler, http.MethodGet, "/opportunities/search?location_id="+location+"&pipeline_stage_id=st_consult", "", ""), http.StatusOK, "opp_maya_whitening")
}

func TestMessagingRespectsDNDAndChannels(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, frontdesk)))
	expect(t, call(t, handler, http.MethodPost, "/conversations/messages", `{"type":"SMS","contactId":"ctc_daniel","message":"Reminder: crown prep Dec 9"}`, ""), http.StatusBadRequest, "DND is active for SMS")
	expect(t, call(t, handler, http.MethodPost, "/conversations/messages", `{"type":"SMS","contactId":"ctc_luis","message":"Hi Luis"}`, ""), http.StatusBadRequest, "phone number")
	sent := expect(t, call(t, handler, http.MethodPost, "/conversations/messages", `{"type":"Email","contactId":"ctc_luis","subject":"Your cleaning","html":"<p>See you Dec 8.</p>"}`, ""), http.StatusOK, `"conversationId"`)
	var out map[string]string
	_ = json.Unmarshal([]byte(sent), &out)
	expect(t, call(t, handler, http.MethodGet, "/conversations/search?locationId="+location+"&contactId=ctc_luis", "", ""), http.StatusOK, out["conversationId"])
}

func TestContactsAndLocationRules(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, frontdesk)))
	expect(t, call(t, handler, http.MethodPost, "/contacts/", `{"locationId":"`+location+`","firstName":"Aisha","email":"Aisha.Rahman@example.com"}`, ""),
		http.StatusBadRequest, "does not allow duplicated contacts", `"contactId":"ctc_aisha"`)
	created := expect(t, call(t, handler, http.MethodPost, "/contacts/", `{"locationId":"`+location+`","firstName":"Omar","lastName":"Haddad","phone":"+15125550111"}`, ""), http.StatusCreated, `"firstName":"Omar"`)
	if !strings.Contains(created, `"id":"highlevel.contact-0001"`) {
		t.Fatalf("created = %s", created)
	}
	expect(t, call(t, handler, http.MethodPut, "/contacts/ctc_aisha", `{"tags":["lead","invisalign","delta-dental"]}`, ""), http.StatusOK, `"succeded":true`, "delta-dental")
	expect(t, call(t, handler, http.MethodGet, "/conversations/search?locationId=someone-else", "", ""), http.StatusForbidden, "does not have access")
	expect(t, call(t, handler, http.MethodGet, "/calendars/events?locationId="+location+"&startTime=0&endTime=1", "", ""), http.StatusUnprocessableEntity, "calendarId, userId or groupId")
	expect(t, call(t, handler, http.MethodGet, "/contacts/ctc_nobody", "", ""), http.StatusBadRequest, "Contact not found")
}

func TestTwoHighLevelInstancesAreIsolated(t *testing.T) {
	doc := loadScenario(t, frontdesk)
	first := newTestHandler(t, openTestDB(t, doc))
	second := newTestHandler(t, openTestDB(t, doc))
	expect(t, call(t, first, http.MethodPut, "/opportunities/opp_maya_whitening", `{"pipelineStageId":"st_consult"}`, ""), http.StatusOK)
	expect(t, call(t, second, http.MethodGet, "/opportunities/opp_maya_whitening", "", ""), http.StatusOK, `"pipelineStageId":"st_inquiry"`)
}
