package sendgrid

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

const trialList = "4b1f6a2e-9c3d-4e5f-8a7b-1c2d3e4f5a6b"

func TestDeliverabilityScenarioValidatesAndRoundTrips(t *testing.T) {
	doc := loadScenario(t, "acme-deliverability.v1.json")
	codec := scenarioCodec{}
	if err := codec.Validate(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	dumped, err := codec.Dump(context.Background(), openTestDB(t, doc), doc.Metadata())
	if err != nil {
		t.Fatal(err)
	}
	before, _ := scenario.CanonicalJSON(doc)
	after, _ := scenario.CanonicalJSON(dumped)
	if string(before) != string(after) {
		t.Fatalf("load/dump changed the baseline:\nbefore=%s\nafter=%s", before, after)
	}
}

func TestDeliverabilityScenarioRejectsAContactOnAMissingList(t *testing.T) {
	doc := loadScenario(t, "acme-deliverability.v1.json")
	var state map[string]any
	_ = json.Unmarshal(doc.State, &state)
	contact := state["contacts"].([]any)[0].(map[string]any)
	contact["list_ids"] = []any{"no-such-list"}
	doc.State, _ = json.Marshal(state)
	if err := (scenarioCodec{}).Validate(context.Background(), doc); err == nil || !strings.Contains(err.Error(), "missing list") {
		t.Fatalf("validate = %v", err)
	}
}

// "Jules says the INV-4812 receipt never arrived": find the bounce, clear it
// once the mailbox is fixed, and resend with the dynamic receipt template.
func TestBouncedReceiptInvestigationAndResend(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-deliverability.v1.json")), &testIDs{})
	call := func(method, path, body string, want int) string {
		t.Helper()
		response := request(t, handler, method, path, body, testToken)
		if response.Code != want {
			t.Fatalf("%s %s = %d %s", method, path, response.Code, response.Body.String())
		}
		return response.Body.String()
	}

	bounce := call(http.MethodGet, "/v3/suppression/bounces/jules@northwind.example", "", http.StatusOK)
	if !strings.Contains(bounce, "over quota") || !strings.Contains(bounce, `"status":"5.2.2"`) {
		t.Fatalf("bounce = %s", bounce)
	}
	if got := call(http.MethodGet, "/v3/suppression/bounces?email=northwind", "", http.StatusOK); !strings.Contains(got, "jules@") || strings.Contains(got, "oldvendor") {
		t.Fatalf("bounces matching northwind = %s", got)
	}
	if got := call(http.MethodGet, "/v3/suppression/blocks/rita@contoso.example", "", http.StatusOK); !strings.Contains(got, "content filter") {
		t.Fatalf("block = %s", got)
	}
	if got := call(http.MethodGet, "/v3/suppression/spam_reports", "", http.StatusOK); !strings.Contains(got, "theo@orbiter.example") {
		t.Fatalf("spam reports = %s", got)
	}
	if got := call(http.MethodGet, "/v3/asm/suppressions/global/marco@tinyshop.example", "", http.StatusOK); !strings.Contains(got, `"recipient_email":"marco@tinyshop.example"`) {
		t.Fatalf("global unsubscribe = %s", got)
	}
	if got := call(http.MethodGet, "/v3/asm/suppressions/global/dana@northwind.example", "", http.StatusOK); strings.TrimSpace(got) != "{}" {
		t.Fatalf("dana is not unsubscribed, got %s", got)
	}

	// Templates default to legacy, as SendGrid does; the receipt is dynamic.
	legacy := call(http.MethodGet, "/v3/templates?page_size=20", "", http.StatusOK)
	if strings.Contains(legacy, "d-3c9b5f1e2a7d4e8f9a0b1c2d3e4f5a6b") || !strings.Contains(legacy, "Invoice receipt (legacy)") {
		t.Fatalf("default template list = %s", legacy)
	}
	dynamic := call(http.MethodGet, "/v3/templates?generations=dynamic&page_size=20", "", http.StatusOK)
	if !strings.Contains(dynamic, "d-3c9b5f1e2a7d4e8f9a0b1c2d3e4f5a6b") || strings.Contains(dynamic, "html_content") {
		t.Fatalf("dynamic template list = %s", dynamic)
	}
	if got := call(http.MethodGet, "/v3/templates/d-3c9b5f1e2a7d4e8f9a0b1c2d3e4f5a6b", "", http.StatusOK); !strings.Contains(got, "{{invoice_number}}") {
		t.Fatalf("template = %s", got)
	}

	call(http.MethodDelete, "/v3/suppression/bounces/jules@northwind.example", "", http.StatusNoContent)
	if got := call(http.MethodGet, "/v3/suppression/bounces/jules@northwind.example", "", http.StatusOK); strings.TrimSpace(got) != "[]" {
		t.Fatalf("bounce after delete = %s", got)
	}
	call(http.MethodPost, "/v3/mail/send", `{"from":{"email":"billing@acme.example"},"template_id":"d-3c9b5f1e2a7d4e8f9a0b1c2d3e4f5a6b",
		"personalizations":[{"to":[{"email":"jules@northwind.example"}],"dynamic_template_data":{"first_name":"Jules","invoice_number":"INV-4812","amount":"$1,240"}}]}`, http.StatusAccepted)
}

func TestAddingALeadToAMarketingList(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-deliverability.v1.json")), &testIDs{})
	before := request(t, handler, http.MethodGet, "/v3/marketing/lists/"+trialList, "", testToken)
	if before.Code != http.StatusOK || !strings.Contains(before.Body.String(), `"contact_count":1`) {
		t.Fatalf("trial list = %d %s", before.Code, before.Body.String())
	}
	missing := request(t, handler, http.MethodPost, "/v3/marketing/contacts/search/emails", `{"emails":["owen@adatum.example"]}`, testToken)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("search for a new lead = %d %s", missing.Code, missing.Body.String())
	}
	job := request(t, handler, http.MethodPut, "/v3/marketing/contacts", `{"list_ids":["`+trialList+`"],"contacts":[{"email":"Owen@Adatum.example","first_name":"Owen","last_name":"Brooks"}]}`, testToken)
	if job.Code != http.StatusAccepted || !strings.Contains(job.Body.String(), `"job_id"`) {
		t.Fatalf("upsert = %d %s", job.Code, job.Body.String())
	}
	found := request(t, handler, http.MethodPost, "/v3/marketing/contacts/search/emails", `{"emails":["owen@adatum.example","nobody@example.com"]}`, testToken)
	if found.Code != http.StatusOK || !strings.Contains(found.Body.String(), `"first_name":"Owen"`) || !strings.Contains(found.Body.String(), `"contact not found"`) {
		t.Fatalf("search = %d %s", found.Code, found.Body.String())
	}
	after := request(t, handler, http.MethodGet, "/v3/marketing/lists/"+trialList+"?contact_sample=true", "", testToken)
	if !strings.Contains(after.Body.String(), `"contact_count":2`) || !strings.Contains(after.Body.String(), "owen@adatum.example") {
		t.Fatalf("trial list after upsert = %s", after.Body.String())
	}
	// Upserting the same address again updates it, not a second contact.
	request(t, handler, http.MethodPut, "/v3/marketing/contacts", `{"contacts":[{"email":"owen@adatum.example","city":"Leeds"}]}`, testToken)
	lists := request(t, handler, http.MethodGet, "/v3/marketing/lists", "", testToken)
	if !strings.Contains(lists.Body.String(), `"contact_count":2,"id":"`+trialList+`"`) {
		t.Fatalf("lists = %s", lists.Body.String())
	}
}

func TestDeliverabilityRejectsWhatSendGridRejects(t *testing.T) {
	handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-deliverability.v1.json")), &testIDs{})
	for _, tc := range []struct {
		name, method, path, body string
		status                   int
		message                  string
	}{
		{"send with an unknown template", http.MethodPost, "/v3/mail/send", `{"from":{"email":"billing@acme.example"},"template_id":"d-00000000000000000000000000000000","personalizations":[{"to":[{"email":"dana@northwind.example"}]}]}`, 400, "template_id"},
		{"upsert onto a missing list", http.MethodPut, "/v3/marketing/contacts", `{"list_ids":["00000000-0000-4000-8000-000000000000"],"contacts":[{"email":"a@b.example"}]}`, 400, "does not exist"},
		{"upsert without an email", http.MethodPut, "/v3/marketing/contacts", `{"contacts":[{"first_name":"Anon"}]}`, 400, "email is required"},
		{"missing template", http.MethodGet, "/v3/templates/d-00000000000000000000000000000000", "", 404, "Not Found"},
		{"template list without page_size", http.MethodGet, "/v3/templates", "", 400, "page_size"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := request(t, handler, tc.method, tc.path, tc.body, testToken)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.message) {
				t.Fatalf("%s %s = %d %s", tc.method, tc.path, response.Code, response.Body.String())
			}
		})
	}
}

func TestTwoSendGridInstancesKeepSuppressionsSeparate(t *testing.T) {
	doc := loadScenario(t, "acme-deliverability.v1.json")
	first := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	second := newTestHandler(t, openTestDB(t, doc), &testIDs{})
	if response := request(t, first, http.MethodDelete, "/v3/suppression/bounces/jules@northwind.example", "", testToken); response.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", response.Code)
	}
	other := request(t, second, http.MethodGet, "/v3/suppression/bounces/jules@northwind.example", "", testToken)
	if !strings.Contains(other.Body.String(), "over quota") {
		t.Fatalf("second instance lost the bounce: %s", other.Body.String())
	}
}
