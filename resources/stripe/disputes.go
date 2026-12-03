package stripe

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/stripe/generated"
)

// Payment intents, charges, disputes and dispute evidence files. Each is
// kept as its Stripe JSON document in the objects table, so responses carry
// Stripe's full object shape and scenario dumps round-trip it exactly.

const (
	objectPaymentIntent = "payment_intent"
	objectCharge        = "charge"
	objectDispute       = "dispute"
	objectFile          = "file"
)

// disputeResponseWindow is how long a new dispute waits for evidence.
const disputeResponseWindow = 14 * 24 * time.Hour

// maxEvidenceFileBytes is Stripe's limit for one dispute_evidence upload.
const maxEvidenceFileBytes = 5 << 20

// testCard is what a test-mode payment method does when confirmed.
type testCard struct {
	brand, last4, funding string
	// disputeReason disputes the charge right after it succeeds.
	disputeReason string
	networkCode   string
}

// testPaymentMethods are Stripe's documented test-mode payment methods.
var testPaymentMethods = map[string]testCard{
	"pm_card_visa":                            {brand: "visa", last4: "4242", funding: "credit"},
	"pm_card_createDispute":                   {brand: "visa", last4: "0259", funding: "credit", disputeReason: "fraudulent", networkCode: "10.4"},
	"pm_card_createDisputeProductNotReceived": {brand: "visa", last4: "2685", funding: "credit", disputeReason: "product_not_received", networkCode: "13.1"},
}

// evidenceText and evidenceFiles are Stripe's dispute evidence fields: the
// file fields take the id of an uploaded dispute_evidence file.
var evidenceText = map[string]struct{}{
	"access_activity_log": {}, "billing_address": {}, "cancellation_policy_disclosure": {}, "cancellation_rebuttal": {},
	"customer_email_address": {}, "customer_name": {}, "customer_purchase_ip": {}, "duplicate_charge_explanation": {},
	"duplicate_charge_id": {}, "product_description": {}, "refund_policy_disclosure": {}, "refund_refusal_explanation": {},
	"service_date": {}, "shipping_address": {}, "shipping_carrier": {}, "shipping_date": {}, "shipping_tracking_number": {},
	"uncategorized_text": {},
}

var evidenceFiles = map[string]struct{}{
	"cancellation_policy": {}, "customer_communication": {}, "customer_signature": {}, "duplicate_charge_documentation": {},
	"receipt": {}, "refund_policy": {}, "service_documentation": {}, "shipping_documentation": {}, "uncategorized_file": {},
}

// maxEvidenceText is Stripe's combined limit for text evidence.
const maxEvidenceText = 150000

type objectRow struct {
	ID      string
	Kind    string
	Seq     int64
	Created int64
	Doc     map[string]any
	Content []byte
}

func (o objectRow) timed() timedRow { return timedRow{ID: o.ID, Created: o.Created, Seq: o.Seq} }

const objectCols = `id, kind, seq, created, doc, content`

func insertObject(ctx context.Context, db execer, row objectRow) error {
	doc, err := json.Marshal(row.Doc)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO objects (`+objectCols+`) VALUES (?,?,?,?,?,?)`, row.ID, row.Kind, row.Seq, row.Created, string(doc), row.Content)
	if err != nil {
		return fmt.Errorf("stripe: insert %s %s: %w", row.Kind, row.ID, err)
	}
	return nil
}

func updateObject(ctx context.Context, db execer, row objectRow) error {
	doc, err := json.Marshal(row.Doc)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `UPDATE objects SET doc=? WHERE id=?`, string(doc), row.ID)
	if err != nil {
		return fmt.Errorf("stripe: update %s %s: %w", row.Kind, row.ID, err)
	}
	return nil
}

func scanObject(row scanner) (objectRow, error) {
	var out objectRow
	var doc string
	var content []byte
	if err := row.Scan(&out.ID, &out.Kind, &out.Seq, &out.Created, &doc, &content); err != nil {
		return objectRow{}, err
	}
	decoder := json.NewDecoder(strings.NewReader(doc))
	decoder.UseNumber()
	if err := decoder.Decode(&out.Doc); err != nil {
		return objectRow{}, fmt.Errorf("stripe: %s %s document: %w", out.Kind, out.ID, err)
	}
	out.Content = content
	return out, nil
}

func getObject(ctx context.Context, db execer, kind, id string) (objectRow, error) {
	return scanObject(db.QueryRowContext(ctx, `SELECT `+objectCols+` FROM objects WHERE kind=? AND id=?`, kind, id))
}

func listObjects(ctx context.Context, db execer, kind string, order string) ([]objectRow, error) {
	query := `SELECT ` + objectCols + ` FROM objects WHERE kind=? ORDER BY created DESC, seq DESC`
	if order == "id" {
		query = `SELECT ` + objectCols + ` FROM objects ORDER BY id`
	}
	var rows *sql.Rows
	var err error
	if order == "id" {
		rows, err = db.QueryContext(ctx, query)
	} else {
		rows, err = db.QueryContext(ctx, query, kind)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []objectRow{}
	for rows.Next() {
		row, err := scanObject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// stripeJSON writes a stored Stripe document. The generated 200 types are
// named []byte, which encoding/json would base64.
type stripeJSON struct{ body []byte }

func jsonDoc(v any) (stripeJSON, error) {
	raw, err := json.Marshal(v)
	return stripeJSON{body: raw}, err
}

func (r stripeJSON) write(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write(append(append([]byte(nil), r.body...), '\n'))
	return err
}

func (r stripeJSON) VisitPostPaymentIntentsResponse(w http.ResponseWriter) error { return r.write(w) }
func (r stripeJSON) VisitGetPaymentIntentsIntentResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r stripeJSON) VisitGetChargesResponse(w http.ResponseWriter) error          { return r.write(w) }
func (r stripeJSON) VisitGetChargesChargeResponse(w http.ResponseWriter) error    { return r.write(w) }
func (r stripeJSON) VisitGetDisputesResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r stripeJSON) VisitGetDisputesDisputeResponse(w http.ResponseWriter) error  { return r.write(w) }
func (r stripeJSON) VisitPostDisputesDisputeResponse(w http.ResponseWriter) error { return r.write(w) }
func (r stripeJSON) VisitPostDisputesDisputeCloseResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r stripeJSON) VisitPostFilesResponse(w http.ResponseWriter) error    { return r.write(w) }
func (r stripeJSON) VisitGetFilesFileResponse(w http.ResponseWriter) error { return r.write(w) }

// stripeFailure writes a Stripe error for any of these operations.
type stripeFailure struct{ failure *queryFailure }

func (f stripeFailure) write(w http.ResponseWriter) error {
	writeStripe(w, f.failure.status, f.failure.body)
	return nil
}

func (f stripeFailure) VisitPostPaymentIntentsResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f stripeFailure) VisitGetPaymentIntentsIntentResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f stripeFailure) VisitGetChargesResponse(w http.ResponseWriter) error       { return f.write(w) }
func (f stripeFailure) VisitGetChargesChargeResponse(w http.ResponseWriter) error { return f.write(w) }
func (f stripeFailure) VisitGetDisputesResponse(w http.ResponseWriter) error      { return f.write(w) }
func (f stripeFailure) VisitGetDisputesDisputeResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f stripeFailure) VisitPostDisputesDisputeResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f stripeFailure) VisitPostDisputesDisputeCloseResponse(w http.ResponseWriter) error {
	return f.write(w)
}
func (f stripeFailure) VisitPostFilesResponse(w http.ResponseWriter) error    { return f.write(w) }
func (f stripeFailure) VisitGetFilesFileResponse(w http.ResponseWriter) error { return f.write(w) }

func failed(f *queryFailure) stripeFailure { return stripeFailure{failure: f} }

// ------------------------------------------------------------------ payment intents

var paymentIntentFields = map[string]struct{}{
	"amount": {}, "currency": {}, "confirm": {}, "customer": {}, "description": {}, "metadata": {}, "payment_method": {}, "receipt_email": {},
}

func (s *server) PostPaymentIntents(ctx context.Context, _ generated.PostPaymentIntentsRequestObject) (generated.PostPaymentIntentsResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return failed(failure), nil
	}
	form, failure := parseWriteForm(values, paymentIntentFields)
	if failure != nil {
		return failed(failure), nil
	}
	rawAmount, ok := form.values["amount"]
	if !ok {
		return failed(fail(400, invalidRequest("Missing required param: amount.", "amount"))), nil
	}
	amount, err := strconv.ParseInt(rawAmount, 10, 64)
	if err != nil || amount < 1 {
		return failed(fail(400, invalidRequest("Invalid integer: "+rawAmount, "amount"))), nil
	}
	currency := strings.ToLower(form.values["currency"])
	if currency == "" {
		return failed(fail(400, invalidRequest("Missing required param: currency.", "currency"))), nil
	}
	method := form.values["payment_method"]
	card, known := testPaymentMethods[method]
	if method != "" && !known {
		return failed(fail(400, resourceMissing("PaymentMethod", method, "payment_method"))), nil
	}
	confirm := false
	if raw, ok := form.values["confirm"]; ok {
		value, failure := parseBoolParam(raw, "confirm")
		if failure != nil {
			return failed(failure), nil
		}
		confirm = value
	}
	if confirm && method == "" {
		return failed(fail(400, invalidRequest("You cannot confirm this PaymentIntent because it's missing a payment method.", "payment_method"))), nil
	}
	var customer any
	if id := form.values["customer"]; id != "" {
		row, err := getCustomer(ctx, s.db, id)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && row.Deleted) {
			return failed(fail(400, resourceMissing("customer", id, "customer"))), nil
		}
		if err != nil {
			return nil, err
		}
		customer = id
	}
	var intent objectRow
	err = s.withTx(ctx, func(tx execer) error {
		now := s.clock.Now().Unix()
		id, err := s.mint(ctx, "payment_intent", "pi_", 24)
		if err != nil {
			return err
		}
		status := "requires_payment_method"
		if method != "" {
			status = "requires_confirmation"
		}
		meta := map[string]string{}
		applyMetadata(&meta, form)
		intent = objectRow{ID: id, Kind: objectPaymentIntent, Created: now, Doc: map[string]any{
			"id": id, "object": "payment_intent", "amount": amount, "amount_received": 0, "currency": currency,
			"customer": customer, "description": nullable(form.values["description"]), "created": now, "latest_charge": nil,
			"livemode": false, "metadata": meta, "payment_method": nullable(method), "payment_method_types": []string{"card"},
			"receipt_email": nullable(form.values["receipt_email"]), "status": status, "client_secret": nil,
		}}
		if intent.Seq, err = nextSeq(ctx, tx, "objects"); err != nil {
			return err
		}
		if err := insertObject(ctx, tx, intent); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "payment_intent.created", intent.Doc, nil, now); err != nil {
			return err
		}
		if !confirm {
			return nil
		}
		charge, err := s.newCharge(ctx, tx, intent, card, method, now)
		if err != nil {
			return err
		}
		intent.Doc["status"] = "succeeded"
		intent.Doc["amount_received"] = amount
		intent.Doc["latest_charge"] = charge.ID
		if err := updateObject(ctx, tx, intent); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "charge.succeeded", charge.Doc, nil, now); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "payment_intent.succeeded", intent.Doc, nil, now); err != nil {
			return err
		}
		if card.disputeReason == "" {
			return nil
		}
		return s.newDispute(ctx, tx, charge, card, now)
	})
	if err != nil {
		return nil, err
	}
	return jsonDoc(intent.Doc)
}

func (s *server) newCharge(ctx context.Context, tx execer, intent objectRow, card testCard, method string, now int64) (objectRow, error) {
	id, err := s.mint(ctx, "charge", "ch_", 24)
	if err != nil {
		return objectRow{}, err
	}
	seq, err := nextSeq(ctx, tx, "objects")
	if err != nil {
		return objectRow{}, err
	}
	email := intent.Doc["receipt_email"]
	charge := objectRow{ID: id, Kind: objectCharge, Seq: seq, Created: now, Doc: map[string]any{
		"id": id, "object": "charge", "amount": intent.Doc["amount"], "amount_captured": intent.Doc["amount"], "amount_refunded": 0,
		"balance_transaction": nil, "captured": true, "created": now, "currency": intent.Doc["currency"], "customer": intent.Doc["customer"],
		"description": intent.Doc["description"], "disputed": false, "livemode": false, "metadata": map[string]string{},
		"billing_details": map[string]any{"address": map[string]any{"city": nil, "country": nil, "line1": nil, "line2": nil, "postal_code": nil, "state": nil}, "email": email, "name": nil, "phone": nil},
		"outcome":         map[string]any{"network_status": "approved_by_network", "reason": nil, "risk_level": "normal", "seller_message": "Payment complete.", "type": "authorized"},
		"paid":            true, "payment_intent": intent.ID, "payment_method": method,
		"payment_method_details": map[string]any{"type": "card", "card": map[string]any{
			"brand": card.brand, "last4": card.last4, "funding": card.funding, "country": "US", "exp_month": 12, "exp_year": 2034,
			"checks": map[string]any{"address_line1_check": nil, "address_postal_code_check": nil, "cvc_check": "pass"},
		}},
		"receipt_email": email, "refunded": false, "status": "succeeded",
	}}
	return charge, insertObject(ctx, tx, charge)
}

func (s *server) newDispute(ctx context.Context, tx execer, charge objectRow, card testCard, now int64) error {
	id, err := s.mint(ctx, "dispute", "dp_", 24)
	if err != nil {
		return err
	}
	seq, err := nextSeq(ctx, tx, "objects")
	if err != nil {
		return err
	}
	evidence := map[string]any{"enhanced_evidence": map[string]any{}}
	for field := range evidenceText {
		evidence[field] = nil
	}
	for field := range evidenceFiles {
		evidence[field] = nil
	}
	dispute := objectRow{ID: id, Kind: objectDispute, Seq: seq, Created: now, Doc: map[string]any{
		"id": id, "object": "dispute", "amount": charge.Doc["amount"], "balance_transactions": []any{}, "charge": charge.ID,
		"created": now, "currency": charge.Doc["currency"], "enhanced_eligibility_types": []any{}, "evidence": evidence,
		"evidence_details": map[string]any{
			"due_by": time.Unix(now, 0).Add(disputeResponseWindow).Unix(), "enhanced_eligibility": map[string]any{},
			"has_evidence": false, "past_due": false, "submission_count": 0,
		},
		"is_charge_refundable": false, "livemode": false, "metadata": map[string]string{}, "payment_intent": charge.Doc["payment_intent"],
		"payment_method_details": map[string]any{"type": "card", "card": map[string]any{"brand": card.brand, "case_type": "chargeback", "network_reason_code": card.networkCode}},
		"reason":                 card.disputeReason, "status": "needs_response",
	}}
	if err := insertObject(ctx, tx, dispute); err != nil {
		return err
	}
	charge.Doc["disputed"] = true
	if err := updateObject(ctx, tx, charge); err != nil {
		return err
	}
	if err := s.addEvent(ctx, tx, "charge.dispute.created", dispute.Doc, nil, now); err != nil {
		return err
	}
	return s.addEvent(ctx, tx, "charge.dispute.funds_withdrawn", dispute.Doc, nil, now)
}

func (s *server) GetPaymentIntentsIntent(ctx context.Context, request generated.GetPaymentIntentsIntentRequestObject) (generated.GetPaymentIntentsIntentResponseObject, error) {
	row, err := getObject(ctx, s.db, objectPaymentIntent, request.Intent)
	if errors.Is(err, sql.ErrNoRows) {
		return failed(fail(404, resourceMissing("payment_intent", request.Intent, "intent"))), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonDoc(row.Doc)
}

// ------------------------------------------------------------------ charges and disputes

func (s *server) GetCharges(ctx context.Context, _ generated.GetChargesRequestObject) (generated.GetChargesResponseObject, error) {
	page, failure, err := s.listPage(ctx, objectCharge, "/v1/charges", map[string]string{"customer": "customer", "payment_intent": "payment_intent"})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return failed(failure), nil
	}
	return jsonDoc(page)
}

func (s *server) GetChargesCharge(ctx context.Context, request generated.GetChargesChargeRequestObject) (generated.GetChargesChargeResponseObject, error) {
	row, err := getObject(ctx, s.db, objectCharge, request.Charge)
	if errors.Is(err, sql.ErrNoRows) {
		return failed(fail(404, resourceMissing("charge", request.Charge, "id"))), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonDoc(row.Doc)
}

func (s *server) GetDisputes(ctx context.Context, _ generated.GetDisputesRequestObject) (generated.GetDisputesResponseObject, error) {
	page, failure, err := s.listPage(ctx, objectDispute, "/v1/disputes", map[string]string{"charge": "charge", "payment_intent": "payment_intent"})
	if err != nil {
		return nil, err
	}
	if failure != nil {
		return failed(failure), nil
	}
	return jsonDoc(page)
}

// listPage lists one kind newest first with Stripe's created filters and
// cursors, plus exact-match filters on document fields (param -> field).
func (s *server) listPage(ctx context.Context, kind, path string, filters map[string]string) (map[string]any, *queryFailure, error) {
	values := currentRequest(ctx).URL.Query()
	selected := map[string]string{}
	rest := url.Values{}
	for key, raw := range values {
		if field, ok := filters[key]; ok {
			if len(raw) > 0 {
				selected[field] = raw[0]
			}
			continue
		}
		rest[key] = raw
	}
	q, failure := parseListQuery(rest, kindObjects)
	if failure != nil {
		return nil, failure, nil
	}
	rows, err := listObjects(ctx, s.db, kind, "")
	if err != nil {
		return nil, nil, err
	}
	var all, filtered []timedRow
	byID := map[string]objectRow{}
	for _, row := range rows {
		all = append(all, row.timed())
		byID[row.ID] = row
		if !createdMatch(row.Created, q) {
			continue
		}
		match := true
		for field, want := range selected {
			if got, _ := row.Doc[field].(string); got != want {
				match = false
			}
		}
		if match {
			filtered = append(filtered, row.timed())
		}
	}
	page, hasMore, failure := pageRows(filtered, all, q, kind)
	if failure != nil {
		return nil, failure, nil
	}
	data := make([]any, 0, len(page))
	for _, item := range page {
		data = append(data, byID[item.ID].Doc)
	}
	return map[string]any{"object": "list", "url": path, "has_more": hasMore, "data": data}, nil, nil
}

func (s *server) GetDisputesDispute(ctx context.Context, request generated.GetDisputesDisputeRequestObject) (generated.GetDisputesDisputeResponseObject, error) {
	row, err := getObject(ctx, s.db, objectDispute, request.Dispute)
	if errors.Is(err, sql.ErrNoRows) {
		return failed(fail(404, resourceMissing("dispute", request.Dispute, "dispute"))), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonDoc(row.Doc)
}

func disputeOpen(doc map[string]any) bool {
	status, _ := doc["status"].(string)
	return status == "needs_response" || status == "warning_needs_response"
}

func (s *server) PostDisputesDispute(ctx context.Context, request generated.PostDisputesDisputeRequestObject) (generated.PostDisputesDisputeResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return failed(failure), nil
	}
	evidence := map[string]string{}
	rest := url.Values{}
	for key, raw := range values {
		root, sub, nested := splitBracket(key)
		if root == "evidence" && nested {
			_, text := evidenceText[sub]
			_, file := evidenceFiles[sub]
			if !text && !file {
				return failed(fail(400, invalidRequest("Received unknown parameter: "+key, key))), nil
			}
			evidence[sub] = raw[len(raw)-1]
			continue
		}
		if root == "evidence" {
			return failed(fail(400, invalidRequest("Invalid evidence: must be a hash.", "evidence"))), nil
		}
		rest[key] = raw
	}
	form, failure := parseWriteForm(rest, map[string]struct{}{"metadata": {}, "submit": {}})
	if failure != nil {
		return failed(failure), nil
	}
	submit := false
	if raw, ok := form.values["submit"]; ok {
		if submit, failure = parseBoolParam(raw, "submit"); failure != nil {
			return failed(failure), nil
		}
	}
	var updated objectRow
	err := s.withTx(ctx, func(tx execer) error {
		row, err := getObject(ctx, tx, objectDispute, request.Dispute)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(404, resourceMissing("dispute", request.Dispute, "dispute"))
		}
		if err != nil {
			return err
		}
		if !disputeOpen(row.Doc) {
			return fail(400, invalidRequest(fmt.Sprintf("This dispute has status %s, so its evidence can no longer be updated.", row.Doc["status"]), ""))
		}
		now := s.clock.Now().Unix()
		details, _ := row.Doc["evidence_details"].(map[string]any)
		if due, _ := toInt64(details["due_by"]); due > 0 && now > due {
			return fail(400, invalidRequest("This dispute's response deadline has passed.", ""))
		}
		before := cloneDoc(row.Doc)
		current, _ := row.Doc["evidence"].(map[string]any)
		textLength := 0
		for field, value := range evidence {
			if _, isFile := evidenceFiles[field]; isFile && value != "" {
				file, err := getObject(ctx, tx, objectFile, value)
				if errors.Is(err, sql.ErrNoRows) {
					return fail(400, resourceMissing("file", value, "evidence["+field+"]"))
				}
				if err != nil {
					return err
				}
				if file.Doc["purpose"] != "dispute_evidence" {
					return fail(400, invalidRequest(fmt.Sprintf("File %s was uploaded with purpose %s; dispute evidence needs purpose dispute_evidence.", value, file.Doc["purpose"]), "evidence["+field+"]"))
				}
			}
			current[field] = nullable(value)
		}
		for field := range evidenceText {
			if text, ok := current[field].(string); ok {
				textLength += len(text)
			}
		}
		if textLength > maxEvidenceText {
			return fail(400, invalidRequest(fmt.Sprintf("Text evidence can be at most %d characters in total.", maxEvidenceText), "evidence"))
		}
		meta := map[string]string{}
		if existing, ok := row.Doc["metadata"].(map[string]any); ok {
			for k, v := range existing {
				meta[k] = fmt.Sprint(v)
			}
		}
		applyMetadata(&meta, form)
		row.Doc["metadata"] = meta
		hasEvidence := false
		for field, value := range current {
			if field != "enhanced_evidence" && value != nil {
				hasEvidence = true
			}
		}
		details["has_evidence"] = hasEvidence
		if submit {
			count, _ := toInt64(details["submission_count"])
			details["submission_count"] = count + 1
			if row.Doc["status"] == "warning_needs_response" {
				row.Doc["status"] = "warning_under_review"
			} else {
				row.Doc["status"] = "under_review"
			}
		}
		if err := updateObject(ctx, tx, row); err != nil {
			return err
		}
		if err := s.addEvent(ctx, tx, "charge.dispute.updated", row.Doc, disputePrevious(before, row.Doc), now); err != nil {
			return err
		}
		// Stripe test mode: this text decides the outcome of a submission.
		if submit {
			switch current["uncategorized_text"] {
			case "winning_evidence":
				if err := s.closeDispute(ctx, tx, &row, "won", now); err != nil {
					return err
				}
				if err := s.addEvent(ctx, tx, "charge.dispute.funds_reinstated", row.Doc, nil, now); err != nil {
					return err
				}
			case "losing_evidence":
				if err := s.closeDispute(ctx, tx, &row, "lost", now); err != nil {
					return err
				}
			}
		}
		updated = row
		return nil
	})
	var rejected *queryFailure
	if errors.As(err, &rejected) {
		return failed(rejected), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonDoc(updated.Doc)
}

func (s *server) closeDispute(ctx context.Context, tx execer, row *objectRow, status string, now int64) error {
	row.Doc["status"] = status
	if err := updateObject(ctx, tx, *row); err != nil {
		return err
	}
	return s.addEvent(ctx, tx, "charge.dispute.closed", row.Doc, nil, now)
}

func (s *server) PostDisputesDisputeClose(ctx context.Context, request generated.PostDisputesDisputeCloseRequestObject) (generated.PostDisputesDisputeCloseResponseObject, error) {
	values, failure := writeValues(currentRequest(ctx))
	if failure != nil {
		return failed(failure), nil
	}
	if _, failure := parseWriteForm(values, map[string]struct{}{}); failure != nil {
		return failed(failure), nil
	}
	var closed objectRow
	err := s.withTx(ctx, func(tx execer) error {
		row, err := getObject(ctx, tx, objectDispute, request.Dispute)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(404, resourceMissing("dispute", request.Dispute, "dispute"))
		}
		if err != nil {
			return err
		}
		if !disputeOpen(row.Doc) {
			return fail(400, invalidRequest(fmt.Sprintf("This dispute has status %s and cannot be closed.", row.Doc["status"]), ""))
		}
		if err := s.closeDispute(ctx, tx, &row, "lost", s.clock.Now().Unix()); err != nil {
			return err
		}
		closed = row
		return nil
	})
	var rejected *queryFailure
	if errors.As(err, &rejected) {
		return failed(rejected), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonDoc(closed.Doc)
}

func disputePrevious(before, after map[string]any) json.RawMessage {
	prev := map[string]any{}
	for _, field := range []string{"evidence", "evidence_details", "metadata", "status"} {
		a, _ := json.Marshal(before[field])
		b, _ := json.Marshal(after[field])
		if !bytes.Equal(a, b) {
			prev[field] = before[field]
		}
	}
	if len(prev) == 0 {
		return json.RawMessage(`{}`)
	}
	raw, _ := json.Marshal(prev)
	return raw
}

// ------------------------------------------------------------------ files

var fileTypes = map[string]string{"application/pdf": "pdf", "image/png": "png", "image/jpeg": "jpg"}

func (s *server) PostFiles(ctx context.Context, request generated.PostFilesRequestObject) (generated.PostFilesResponseObject, error) {
	fields := map[string]string{}
	var content []byte
	var filename, contentType string
	for {
		part, err := request.Body.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return failed(fail(400, invalidRequest("Invalid request (check your POST parameters): unable to parse request body", ""))), nil
		}
		name := part.FormName()
		switch {
		case name == "file":
			filename = part.FileName()
			contentType = part.Header.Get("Content-Type")
			content, err = io.ReadAll(io.LimitReader(part, maxEvidenceFileBytes+1))
			if err != nil {
				return nil, err
			}
		case name == "purpose":
			value, err := io.ReadAll(io.LimitReader(part, 256))
			if err != nil {
				return nil, err
			}
			fields[name] = string(value)
		default:
			return failed(fail(400, invalidRequest("Received unknown parameter: "+name, name))), nil
		}
		_ = part.Close()
	}
	purpose := fields["purpose"]
	if purpose == "" {
		return failed(fail(400, invalidRequest("Missing required param: purpose.", "purpose"))), nil
	}
	if purpose != "dispute_evidence" {
		return failed(fail(400, invalidRequest("Invalid purpose: this sandbox accepts dispute_evidence uploads.", "purpose"))), nil
	}
	if filename == "" {
		return failed(fail(400, invalidRequest("Missing required param: file.", "file"))), nil
	}
	if len(content) > maxEvidenceFileBytes {
		return failed(fail(400, invalidRequest("The file you uploaded is too large. dispute_evidence files can be at most 5 MB.", "file"))), nil
	}
	kind := fileTypes[strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))]
	if kind == "" {
		kind = fileTypes[http.DetectContentType(content)]
	}
	if kind == "" {
		return failed(fail(400, invalidRequest("Invalid file: dispute_evidence files must be PDF, JPEG or PNG.", "file"))), nil
	}
	var row objectRow
	err := s.withTx(ctx, func(tx execer) error {
		id, err := s.mint(ctx, "file", "file_", 24)
		if err != nil {
			return err
		}
		seq, err := nextSeq(ctx, tx, "objects")
		if err != nil {
			return err
		}
		now := s.clock.Now().Unix()
		row = objectRow{ID: id, Kind: objectFile, Seq: seq, Created: now, Content: content, Doc: map[string]any{
			"id": id, "object": "file", "created": now, "expires_at": nil, "filename": filename, "links": nil,
			"purpose": purpose, "size": len(content), "title": nil, "type": kind, "url": "https://files.stripe.com/v1/files/" + id + "/contents",
		}}
		return insertObject(ctx, tx, row)
	})
	if err != nil {
		return nil, err
	}
	return jsonDoc(row.Doc)
}

func (s *server) GetFilesFile(ctx context.Context, request generated.GetFilesFileRequestObject) (generated.GetFilesFileResponseObject, error) {
	row, err := getObject(ctx, s.db, objectFile, request.File)
	if errors.Is(err, sql.ErrNoRows) {
		return failed(fail(404, resourceMissing("file", request.File, "file"))), nil
	}
	if err != nil {
		return nil, err
	}
	return jsonDoc(row.Doc)
}

// isMultipartUpload says whether a request is a file upload, which the
// strict handler reads as a multipart stream rather than a form.
func isMultipartUpload(r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/files" {
		return false
	}
	return strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data")
}

// ------------------------------------------------------------------ helpers

func nullable(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	}
	return 0, false
}

func cloneDoc(doc map[string]any) map[string]any {
	raw, _ := json.Marshal(doc)
	out := map[string]any{}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	_ = decoder.Decode(&out)
	return out
}
