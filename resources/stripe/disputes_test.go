package stripe

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"

	"github.com/dumbmachine/fabricate/scenario"
)

func upload(t *testing.T, handler http.Handler, purpose, filename, contentType string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if purpose != "" {
		_ = writer.WriteField("purpose", purpose)
	}
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	header.Set("Content-Type", contentType)
	part, _ := writer.CreatePart(header)
	_, _ = part.Write(data)
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "https://files.stripe.com/v1/files", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func disputeEvents(t *testing.T, handler http.Handler, dispute string) []string {
	t.Helper()
	var events struct {
		Data []struct {
			Type string `json:"type"`
			Data struct {
				Object map[string]any `json:"object"`
			} `json:"data"`
		} `json:"data"`
	}
	decodeJSON(t, request(t, handler, http.MethodGet, "/v1/events?type=charge.dispute.*&limit=100", "", testToken), &events)
	var out []string
	for i := len(events.Data) - 1; i >= 0; i-- {
		if events.Data[i].Data.Object["id"] == dispute {
			out = append(out, events.Data[i].Type)
		}
	}
	return out
}

// A test card that disputes its charge opens a dispute; evidence is saved,
// files are attached, and submitting with Stripe's test text closes it.
// Each account keeps its own disputes.
func TestDisputeLifecycle(t *testing.T) {
	for _, account := range []string{"acme", "globex"} {
		t.Run(account, func(t *testing.T) {
			handler := newTestHandler(t, openTestDB(t, loadScenario(t, "acme-billing.v1.json")), &testIDs{})

			// JSON bodies are refused, as by Stripe.
			req := httptest.NewRequest(http.MethodPost, "/v1/payment_intents", strings.NewReader(`{"amount":4900,"currency":"usd"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+testToken)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("JSON body: %d %s", rec.Code, rec.Body.String())
			}

			form := url.Values{"amount": {"4900"}, "currency": {"usd"}, "payment_method": {"pm_card_createDispute"}, "confirm": {"true"}, "receipt_email": {account + "@customers.example"}}
			rec = request(t, handler, http.MethodPost, "/v1/payment_intents", form.Encode(), testToken)
			var intent map[string]any
			decodeJSON(t, rec, &intent)
			if rec.Code != 200 || intent["status"] != "succeeded" || intent["latest_charge"] == nil {
				t.Fatalf("payment intent: %d %v", rec.Code, intent)
			}
			charge := intent["latest_charge"].(string)

			var list struct {
				Data []map[string]any `json:"data"`
			}
			decodeJSON(t, request(t, handler, http.MethodGet, "/v1/disputes?charge="+charge, "", testToken), &list)
			if len(list.Data) != 1 || list.Data[0]["reason"] != "fraudulent" || list.Data[0]["status"] != "needs_response" {
				t.Fatalf("disputes = %v", list.Data)
			}
			dispute := list.Data[0]["id"].(string)
			var chargeDoc map[string]any
			decodeJSON(t, request(t, handler, http.MethodGet, "/v1/charges/"+charge, "", testToken), &chargeDoc)
			if chargeDoc["disputed"] != true || chargeDoc["receipt_email"] != account+"@customers.example" {
				t.Fatalf("charge = %v", chargeDoc)
			}

			// Uploads: a PDF for dispute evidence; anything else is refused.
			rec = upload(t, handler, "dispute_evidence", "activity.pdf", "application/pdf", []byte("%PDF-1.7 login history"))
			var file map[string]any
			decodeJSON(t, rec, &file)
			if rec.Code != 200 || file["purpose"] != "dispute_evidence" || file["type"] != "pdf" {
				t.Fatalf("upload: %d %v", rec.Code, file)
			}
			for name, bad := range map[string]*httptest.ResponseRecorder{
				"no purpose": upload(t, handler, "", "a.pdf", "application/pdf", []byte("%PDF")),
				"text file":  upload(t, handler, "dispute_evidence", "a.txt", "text/plain", []byte("hello")),
				"too large":  upload(t, handler, "dispute_evidence", "a.pdf", "application/pdf", bytes.Repeat([]byte("x"), maxEvidenceFileBytes+1)),
			} {
				if bad.Code != http.StatusBadRequest {
					t.Fatalf("%s upload: %d %s", name, bad.Code, bad.Body.String())
				}
			}

			// Unknown evidence fields and missing files are refused.
			for _, bad := range []url.Values{
				{"evidence[favorite_color]": {"blue"}},
				{"evidence[receipt]": {"file_doesnotexist"}},
			} {
				if rec := request(t, handler, http.MethodPost, "/v1/disputes/"+dispute, bad.Encode(), testToken); rec.Code != http.StatusBadRequest {
					t.Fatalf("evidence %v: %d %s", bad, rec.Code, rec.Body.String())
				}
			}

			// Save a draft, then submit.
			draft := url.Values{"evidence[access_activity_log]": {"14 logins from 203.0.113.9 after the charge"}, "evidence[service_documentation]": {file["id"].(string)}, "metadata[case]": {account}}
			var saved map[string]any
			decodeJSON(t, request(t, handler, http.MethodPost, "/v1/disputes/"+dispute, draft.Encode(), testToken), &saved)
			details := saved["evidence_details"].(map[string]any)
			if saved["status"] != "needs_response" || details["has_evidence"] != true || details["submission_count"] != float64(0) {
				t.Fatalf("draft = %v", saved)
			}
			submit := url.Values{"evidence[uncategorized_text]": {"winning_evidence"}, "submit": {"true"}}
			var won map[string]any
			decodeJSON(t, request(t, handler, http.MethodPost, "/v1/disputes/"+dispute, submit.Encode(), testToken), &won)
			evidence := won["evidence"].(map[string]any)
			if won["status"] != "won" || evidence["service_documentation"] != file["id"] || evidence["access_activity_log"] == nil {
				t.Fatalf("submitted = %v", won)
			}
			if got := strings.Join(disputeEvents(t, handler, dispute), ","); got != "charge.dispute.created,charge.dispute.funds_withdrawn,charge.dispute.updated,charge.dispute.updated,charge.dispute.closed,charge.dispute.funds_reinstated" {
				t.Fatalf("events = %s", got)
			}
			if rec := request(t, handler, http.MethodPost, "/v1/disputes/"+dispute, url.Values{"evidence[uncategorized_text]": {"more"}}.Encode(), testToken); rec.Code != http.StatusBadRequest {
				t.Fatalf("update after close: %d", rec.Code)
			}

			// A second dispute is accepted (closed as lost).
			form.Set("payment_method", "pm_card_createDisputeProductNotReceived")
			decodeJSON(t, request(t, handler, http.MethodPost, "/v1/payment_intents", form.Encode(), testToken), &intent)
			decodeJSON(t, request(t, handler, http.MethodGet, "/v1/disputes?payment_intent="+intent["id"].(string), "", testToken), &list)
			if len(list.Data) != 1 || list.Data[0]["reason"] != "product_not_received" {
				t.Fatalf("second dispute = %v", list.Data)
			}
			var lost map[string]any
			decodeJSON(t, request(t, handler, http.MethodPost, "/v1/disputes/"+list.Data[0]["id"].(string)+"/close", "", testToken), &lost)
			if lost["status"] != "lost" {
				t.Fatalf("closed = %v", lost)
			}
			decodeJSON(t, request(t, handler, http.MethodGet, "/v1/disputes", "", testToken), &list)
			if len(list.Data) != 2 {
				t.Fatalf("account has %d disputes, want its own 2", len(list.Data))
			}

			// An unknown test payment method fails explicitly.
			form.Set("payment_method", "pm_card_unknown")
			if rec := request(t, handler, http.MethodPost, "/v1/payment_intents", form.Encode(), testToken); rec.Code != http.StatusBadRequest {
				t.Fatalf("unknown payment method: %d", rec.Code)
			}
		})
	}
}

// The state with disputes and files dumps to a scenario that loads again.
func TestDisputeStateRoundTrips(t *testing.T) {
	db := openTestDB(t, loadScenario(t, "acme-billing.v1.json"))
	handler := newTestHandler(t, db, &testIDs{})
	form := url.Values{"amount": {"1200"}, "currency": {"eur"}, "payment_method": {"pm_card_createDispute"}, "confirm": {"true"}}
	if rec := request(t, handler, http.MethodPost, "/v1/payment_intents", form.Encode(), testToken); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if rec := upload(t, handler, "dispute_evidence", "r.png", "image/png", []byte("\x89PNG\r\n\x1a\nimage")); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	codec := scenarioCodec{}
	doc, err := codec.Dump(context.Background(), db, scenario.Metadata{ID: "stripe.dump.v1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := codec.Validate(context.Background(), doc); err != nil {
		t.Fatalf("dumped state does not validate: %v", err)
	}
	reloaded := openTestDB(t, doc)
	again, err := codec.Dump(context.Background(), reloaded, scenario.Metadata{ID: "stripe.dump.v1"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(doc.State, again.State) {
		t.Fatal("state changed across a dump and load")
	}
	if !strings.Contains(string(doc.State), `"kind":"dispute"`) || !strings.Contains(string(doc.State), `"kind":"file"`) {
		t.Fatal("dump is missing disputes or files")
	}
}
