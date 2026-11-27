package gmail

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

func rawMail(to, subject, body string) string {
	text := "From: support@acme.test\r\nTo: " + to + "\r\nSubject: " + subject + "\r\n\r\n" + body
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func draftsHandler(t *testing.T) http.Handler {
	t.Helper()
	doc := loadScenario(t, "acme-corp.v1.json")
	return newTestHandler(t, openTestDB(t, doc), &testIDs{})
}

func decode(t *testing.T, recorder *httptest.ResponseRecorder, into any) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body.String(), err)
	}
}

type draftBody struct {
	ID      string `json:"id"`
	Message struct {
		ID       string   `json:"id"`
		ThreadID string   `json:"threadId"`
		LabelIDs []string `json:"labelIds"`
		Raw      string   `json:"raw"`
		Payload  *struct {
			Headers []struct{ Name, Value string } `json:"headers"`
			Body    struct{ Size int }             `json:"body"`
		} `json:"payload"`
	} `json:"message"`
}

func TestDraftLifecycle(t *testing.T) {
	handler := draftsHandler(t)
	create := func(raw string) draftBody {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"message": map[string]any{"raw": raw}})
		response := request(t, handler, "POST", "/gmail/v1/users/me/drafts", string(body), testToken)
		if response.Code != 200 {
			t.Fatalf("create = %d %s", response.Code, response.Body)
		}
		var draft draftBody
		decode(t, response, &draft)
		return draft
	}
	draft := create(rawMail("ceo@acme.test", "Draft one", "First body"))
	if draft.ID == "" || draft.Message.ID == "" || draft.Message.ThreadID == "" || len(draft.Message.LabelIDs) != 1 || draft.Message.LabelIDs[0] != "DRAFT" {
		t.Fatalf("draft = %+v", draft)
	}

	// get: formats behave like messages.get.
	get := func(format string) draftBody {
		t.Helper()
		path := "/gmail/v1/users/me/drafts/" + draft.ID
		if format != "" {
			path += "?format=" + format
		}
		response := request(t, handler, "GET", path, "", testToken)
		if response.Code != 200 {
			t.Fatalf("get %s = %d %s", format, response.Code, response.Body)
		}
		var got draftBody
		decode(t, response, &got)
		return got
	}
	if full := get(""); full.Message.Payload == nil || full.Message.Payload.Body.Size == 0 {
		t.Fatalf("full draft = %+v", full)
	}
	if minimal := get("minimal"); minimal.Message.Payload != nil || minimal.Message.Raw != "" {
		t.Fatalf("minimal draft = %+v", minimal)
	}
	if meta := get("metadata"); meta.Message.Payload == nil || meta.Message.Payload.Body.Size != 0 || len(meta.Message.Payload.Headers) == 0 {
		t.Fatalf("metadata draft = %+v", meta)
	}
	rawDraft := get("raw")
	decoded, err := base64.RawURLEncoding.DecodeString(rawDraft.Message.Raw)
	if err != nil || !strings.Contains(string(decoded), "Subject: Draft one") || !strings.Contains(string(decoded), "First body") {
		t.Fatalf("raw draft = %q (%v)", decoded, err)
	}

	// drafts appear in messages.list by label and by search, and in drafts.list.
	for _, path := range []string{"/gmail/v1/users/me/messages?labelIds=DRAFT", "/gmail/v1/users/me/messages?q=in:drafts"} {
		response := request(t, handler, "GET", path, "", testToken)
		var list struct{ Messages []struct{ ID string } }
		decode(t, response, &list)
		if len(list.Messages) != 1 || list.Messages[0].ID != draft.Message.ID {
			t.Fatalf("%s = %s", path, response.Body)
		}
	}
	response := request(t, handler, "GET", "/gmail/v1/users/me/drafts", "", testToken)
	var list struct {
		Drafts []struct {
			ID      string
			Message struct{ ID, ThreadID string }
		}
		ResultSizeEstimate int
	}
	decode(t, response, &list)
	if len(list.Drafts) != 1 || list.Drafts[0].ID != draft.ID || list.Drafts[0].Message.ID != draft.Message.ID || list.ResultSizeEstimate != 1 {
		t.Fatalf("drafts.list = %s", response.Body)
	}
	response = request(t, handler, "GET", "/gmail/v1/users/me/drafts?q=nomatchhere", "", testToken)
	if strings.Contains(response.Body.String(), `"drafts"`) {
		t.Fatalf("empty drafts.list should omit drafts, got %s", response.Body)
	}

	// update keeps the draft id and thread, replaces the message.
	body, _ := json.Marshal(map[string]any{"message": map[string]any{"raw": rawMail("ceo@acme.test", "Draft two", "Second body")}})
	response = request(t, handler, "PUT", "/gmail/v1/users/me/drafts/"+draft.ID, string(body), testToken)
	if response.Code != 200 {
		t.Fatalf("update = %d %s", response.Code, response.Body)
	}
	var updated draftBody
	decode(t, response, &updated)
	if updated.ID != draft.ID || updated.Message.ID == draft.Message.ID || updated.Message.ThreadID != draft.Message.ThreadID {
		t.Fatalf("updated = %+v, original = %+v", updated, draft)
	}
	if old := request(t, handler, "GET", "/gmail/v1/users/me/messages/"+draft.Message.ID, "", testToken); old.Code != 404 {
		t.Fatalf("replaced draft message still readable: %d", old.Code)
	}
	draft = updated

	// send moves the draft into SENT and returns a Message; the draft is gone.
	body, _ = json.Marshal(map[string]any{"id": draft.ID})
	response = request(t, handler, "POST", "/gmail/v1/users/me/drafts/send", string(body), testToken)
	if response.Code != 200 {
		t.Fatalf("send = %d %s", response.Code, response.Body)
	}
	var sent draftBody
	decode(t, response, &sent.Message)
	if sent.Message.ID != draft.Message.ID || len(sent.Message.LabelIDs) != 1 || sent.Message.LabelIDs[0] != "SENT" {
		t.Fatalf("sent = %s", response.Body)
	}
	if again := request(t, handler, "GET", "/gmail/v1/users/me/drafts/"+draft.ID, "", testToken); again.Code != 404 {
		t.Fatalf("sent draft still exists: %d", again.Code)
	}
	response = request(t, handler, "GET", "/gmail/v1/users/me/messages?q=in:drafts", "", testToken)
	if strings.Contains(response.Body.String(), draft.Message.ID) {
		t.Fatalf("sent message still in drafts: %s", response.Body)
	}
	response = request(t, handler, "GET", "/gmail/v1/users/me/messages?q=in:sent+subject:%22Draft%20two%22", "", testToken)
	if !strings.Contains(response.Body.String(), draft.Message.ID) {
		t.Fatalf("sent draft not found in sent mail: %s", response.Body)
	}
}

func TestDraftDeleteAndErrors(t *testing.T) {
	handler := draftsHandler(t)
	body, _ := json.Marshal(map[string]any{"message": map[string]any{"raw": rawMail("a@b.test", "Bye", "x")}})
	var draft draftBody
	decode(t, request(t, handler, "POST", "/gmail/v1/users/me/drafts", string(body), testToken), &draft)

	response := request(t, handler, "DELETE", "/gmail/v1/users/me/drafts/"+draft.ID, "", testToken)
	if response.Code != 204 || response.Body.Len() != 0 {
		t.Fatalf("delete = %d %q", response.Code, response.Body)
	}
	for _, c := range []struct {
		method, path, body string
	}{
		{"GET", "/gmail/v1/users/me/drafts/" + draft.ID, ""},
		{"DELETE", "/gmail/v1/users/me/drafts/" + draft.ID, ""},
		{"PUT", "/gmail/v1/users/me/drafts/" + draft.ID, string(body)},
		{"POST", "/gmail/v1/users/me/drafts/send", `{"id":"` + draft.ID + `"}`},
	} {
		response := request(t, handler, c.method, c.path, c.body, testToken)
		if response.Code != 404 || !strings.Contains(response.Body.String(), "Requested entity was not found.") {
			t.Fatalf("%s %s = %d %s", c.method, c.path, response.Code, response.Body)
		}
	}
	if response := request(t, handler, "POST", "/gmail/v1/users/me/drafts", `{"message":{"raw":"!!!not base64"}}`, testToken); response.Code != 400 {
		t.Fatalf("bad raw = %d %s", response.Code, response.Body)
	}
	// A draft without a recipient cannot be sent.
	noTo, _ := json.Marshal(map[string]any{"message": map[string]any{"raw": base64.RawURLEncoding.EncodeToString([]byte("Subject: no to\r\n\r\nhi"))}})
	var empty draftBody
	decode(t, request(t, handler, "POST", "/gmail/v1/users/me/drafts", string(noTo), testToken), &empty)
	response = request(t, handler, "POST", "/gmail/v1/users/me/drafts/send", `{"id":"`+empty.ID+`"}`, testToken)
	if response.Code != 400 || !strings.Contains(response.Body.String(), "Recipient address required") {
		t.Fatalf("send without recipient = %d %s", response.Code, response.Body)
	}
	if response := request(t, handler, "GET", "/gmail/v1/users/me/drafts", "", ""); response.Code != 401 {
		t.Fatalf("unauthenticated = %d", response.Code)
	}
}

func TestDraftsRoundTripInScenario(t *testing.T) {
	doc := loadScenario(t, "acme-corp.v1.json")
	db := openTestDB(t, doc)
	handler := newTestHandler(t, db, &testIDs{})
	body, _ := json.Marshal(map[string]any{"message": map[string]any{"raw": rawMail("a@b.test", "Keep", "x")}})
	var draft draftBody
	decode(t, request(t, handler, "POST", "/gmail/v1/users/me/drafts", string(body), testToken), &draft)
	dumped, err := (scenarioCodec{}).Dump(t.Context(), db, doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dumped.State), `"drafts":[{"id":"`+draft.ID+`"`) {
		t.Fatalf("dump lost the draft: %s", dumped.State)
	}
	reload := openTestDB(t, dumped)
	reloaded := newTestHandler(t, reload, &testIDs{})
	if response := request(t, reloaded, "GET", "/gmail/v1/users/me/drafts/"+draft.ID, "", testToken); response.Code != 200 {
		t.Fatalf("reloaded draft = %d %s", response.Code, response.Body)
	}
	var _ scenario.Document = dumped
}
