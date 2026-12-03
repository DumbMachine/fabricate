package stripe

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/dumbmachine/fabricate/scenario"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed schema.sql
var schemaSQL string

//go:embed scenario.schema.json
var scenarioSchema []byte

//go:embed scenarios/*.json
var builtInScenarios embed.FS

var compiledScenarioSchema = func() *jsonschema.Schema {
	parsed, err := jsonschema.UnmarshalJSON(bytes.NewReader(scenarioSchema))
	if err != nil {
		panic(fmt.Sprintf("stripe: parse embedded scenario schema: %v", err))
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("stripe-scenario.json", parsed); err != nil {
		panic(fmt.Sprintf("stripe: add embedded scenario schema: %v", err))
	}
	compiled, err := compiler.Compile("stripe-scenario.json")
	if err != nil {
		panic(fmt.Sprintf("stripe: compile embedded scenario schema: %v", err))
	}
	return compiled
}()

type scenarioCodec struct{}

type fixtureState struct {
	Customers   []fixtureCustomer    `json:"customers"`
	Products    []fixtureProduct     `json:"products"`
	Events      []fixtureEvent       `json:"events"`
	Idempotency []fixtureIdempotency `json:"idempotency_keys"`
	// Objects are payment intents, charges, disputes and files as their
	// Stripe documents. A file's bytes are base64 in content.
	Objects []fixtureObject `json:"objects,omitempty"`
}

type fixtureObject struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Seq     int64           `json:"seq"`
	Created int64           `json:"created"`
	Doc     json.RawMessage `json:"doc"`
	Content []byte          `json:"content,omitempty"`
}

var objectIDPatterns = map[string]*regexp.Regexp{
	objectPaymentIntent: regexp.MustCompile(`^pi_[A-Za-z0-9]{24}$`),
	objectCharge:        regexp.MustCompile(`^ch_[A-Za-z0-9]{24}$`),
	objectDispute:       regexp.MustCompile(`^dp_[A-Za-z0-9]{24}$`),
	objectFile:          regexp.MustCompile(`^file_[A-Za-z0-9]{24}$`),
}

type fixtureCustomer struct {
	ID               string            `json:"id"`
	Seq              int64             `json:"seq"`
	Created          int64             `json:"created"`
	Email            *string           `json:"email"`
	Name             *string           `json:"name"`
	Description      *string           `json:"description"`
	Metadata         map[string]string `json:"metadata"`
	InvoicePrefix    string            `json:"invoice_prefix"`
	Deleted          bool              `json:"deleted"`
	Balance          int64             `json:"balance"`
	Currency         *string           `json:"currency"`
	Delinquent       bool              `json:"delinquent"`
	TaxExempt        string            `json:"tax_exempt"`
	PreferredLocales []string          `json:"preferred_locales"`
}

type fixtureProduct struct {
	ID                string            `json:"id"`
	Seq               int64             `json:"seq"`
	Active            bool              `json:"active"`
	Created           int64             `json:"created"`
	Updated           int64             `json:"updated"`
	Name              string            `json:"name"`
	Description       *string           `json:"description"`
	Metadata          map[string]string `json:"metadata"`
	URL               *string           `json:"url"`
	Images            []string          `json:"images"`
	MarketingFeatures []string          `json:"marketing_features"`
}

type fixtureEvent struct {
	ID              string           `json:"id"`
	Seq             int64            `json:"seq"`
	Type            string           `json:"type"`
	Created         int64            `json:"created"`
	APIVersion      string           `json:"api_version"`
	RequestID       *string          `json:"request_id"`
	IdempotencyKey  *string          `json:"idempotency_key"`
	DeliverySuccess bool             `json:"delivery_success"`
	PendingWebhooks int64            `json:"pending_webhooks"`
	DataObject      json.RawMessage  `json:"data_object"`
	Previous        *json.RawMessage `json:"previous_attributes"`
}

type fixtureIdempotency struct {
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint"`
	Status      int    `json:"status"`
	Body        string `json:"body"`
}

var (
	customerIDPattern = regexp.MustCompile(`^cus_[A-Za-z0-9]{14}$`)
	productIDPattern  = regexp.MustCompile(`^prod_[A-Za-z0-9]{14}$`)
	requestIDPattern  = regexp.MustCompile(`^req_[A-Za-z0-9]{14}$`)
)

func (scenarioCodec) Validate(_ context.Context, doc scenario.Document) error {
	if err := doc.ValidateEnvelope(); err != nil {
		return err
	}
	if doc.Resource != "stripe" || doc.ResourceVersion != APIVersion {
		return fmt.Errorf("stripe scenario: expected resource stripe %s, got %s %s", APIVersion, doc.Resource, doc.ResourceVersion)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc.State))
	if err != nil {
		return fmt.Errorf("stripe scenario: decode state for schema validation: %w", err)
	}
	if err := compiledScenarioSchema.Validate(instance); err != nil {
		return fmt.Errorf("stripe scenario: schema validation: %w", err)
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	customers := map[string]fixtureCustomer{}
	products := map[string]fixtureProduct{}
	seqs := map[string]map[int64]struct{}{"customers": {}, "products": {}, "events": {}}
	for i, row := range state.Customers {
		if _, ok := customers[row.ID]; ok {
			return fmt.Errorf("stripe scenario: duplicate customer id %q", row.ID)
		}
		if _, ok := seqs["customers"][row.Seq]; ok {
			return fmt.Errorf("stripe scenario: duplicate customer seq %d", row.Seq)
		}
		seqs["customers"][row.Seq] = struct{}{}
		customers[row.ID] = row
		if row.Email != nil && !stringsContainsAt(*row.Email) {
			return fmt.Errorf("stripe scenario: customers[%d] email %q", i, *row.Email)
		}
	}
	for _, row := range state.Products {
		if _, ok := products[row.ID]; ok {
			return fmt.Errorf("stripe scenario: duplicate product id %q", row.ID)
		}
		if _, ok := seqs["products"][row.Seq]; ok {
			return fmt.Errorf("stripe scenario: duplicate product seq %d", row.Seq)
		}
		seqs["products"][row.Seq] = struct{}{}
		products[row.ID] = row
	}
	objects := map[string]string{}
	seqs["objects"] = map[int64]struct{}{}
	for i, row := range state.Objects {
		pattern, ok := objectIDPatterns[row.Kind]
		if !ok || !pattern.MatchString(row.ID) {
			return fmt.Errorf("stripe scenario: objects[%d] is not a payment_intent, charge, dispute or file id: %s %q", i, row.Kind, row.ID)
		}
		if _, dup := objects[row.ID]; dup {
			return fmt.Errorf("stripe scenario: duplicate object id %q", row.ID)
		}
		if _, dup := seqs["objects"][row.Seq]; dup {
			return fmt.Errorf("stripe scenario: duplicate object seq %d", row.Seq)
		}
		seqs["objects"][row.Seq] = struct{}{}
		var doc map[string]any
		if err := json.Unmarshal(row.Doc, &doc); err != nil || doc["id"] != row.ID || doc["object"] != row.Kind {
			return fmt.Errorf("stripe scenario: objects[%d] doc is not the %s %s", i, row.Kind, row.ID)
		}
		objects[row.ID] = row.Kind
	}
	seenEvents := map[string]struct{}{}
	for i, row := range state.Events {
		if _, ok := seenEvents[row.ID]; ok {
			return fmt.Errorf("stripe scenario: duplicate event id %q", row.ID)
		}
		seenEvents[row.ID] = struct{}{}
		if _, ok := seqs["events"][row.Seq]; ok {
			return fmt.Errorf("stripe scenario: duplicate event seq %d", row.Seq)
		}
		seqs["events"][row.Seq] = struct{}{}
		if row.APIVersion != APIVersion {
			return fmt.Errorf("stripe scenario: events[%d] api_version %q", i, row.APIVersion)
		}
		if row.RequestID != nil && !requestIDPattern.MatchString(*row.RequestID) {
			return fmt.Errorf("stripe scenario: events[%d] request_id %q", i, *row.RequestID)
		}
		var object map[string]any
		if err := json.Unmarshal(row.DataObject, &object); err != nil {
			return fmt.Errorf("stripe scenario: events[%d] data_object: %w", i, err)
		}
		id, _ := object["id"].(string)
		kind, _ := object["object"].(string)
		switch row.Type {
		case "customer.created", "customer.updated":
			if kind != "customer" || !customerIDPattern.MatchString(id) {
				return fmt.Errorf("stripe scenario: events[%d] data_object is not a customer", i)
			}
			if _, ok := customers[id]; !ok {
				return fmt.Errorf("stripe scenario: events[%d] customer %s is not in state", i, id)
			}
		case "customer.deleted":
			deleted, _ := object["deleted"].(bool)
			if kind != "customer" || !deleted || !customerIDPattern.MatchString(id) {
				return fmt.Errorf("stripe scenario: events[%d] data_object is not a deleted customer", i)
			}
			customer, ok := customers[id]
			if !ok || !customer.Deleted {
				return fmt.Errorf("stripe scenario: events[%d] deleted customer %s is not marked deleted", i, id)
			}
		case "product.created", "product.updated":
			if kind != "product" || !productIDPattern.MatchString(id) {
				return fmt.Errorf("stripe scenario: events[%d] data_object is not a product", i)
			}
			if _, ok := products[id]; !ok {
				return fmt.Errorf("stripe scenario: events[%d] product %s is not in state", i, id)
			}
		case "payment_intent.created", "payment_intent.succeeded", "charge.succeeded",
			"charge.dispute.created", "charge.dispute.updated", "charge.dispute.closed",
			"charge.dispute.funds_withdrawn", "charge.dispute.funds_reinstated":
			if objects[id] != kind {
				return fmt.Errorf("stripe scenario: events[%d] %s %s is not in objects", i, kind, id)
			}
		default:
			return fmt.Errorf("stripe scenario: events[%d] unsupported type %q", i, row.Type)
		}
		if stringsHasSuffix(row.Type, ".updated") && row.Previous == nil {
			return fmt.Errorf("stripe scenario: events[%d] updated event requires previous_attributes", i)
		}
	}
	seenKeys := map[string]struct{}{}
	for _, row := range state.Idempotency {
		if _, ok := seenKeys[row.Key]; ok {
			return fmt.Errorf("stripe scenario: duplicate idempotency key %q", row.Key)
		}
		seenKeys[row.Key] = struct{}{}
	}
	return nil
}

func stringsContainsAt(email string) bool {
	at := -1
	for i := 0; i < len(email); i++ {
		if email[i] == '@' {
			at = i
			break
		}
	}
	return at > 0 && at < len(email)-1 && !bytes.Contains([]byte(email), []byte(" "))
}

func stringsHasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}

func (scenarioCodec) Initialize(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("stripe scenario: initialize: %w", err)
	}
	return nil
}

func (codec scenarioCodec) Load(ctx context.Context, db *sql.DB, doc scenario.Document) error {
	if err := codec.Validate(ctx, doc); err != nil {
		return err
	}
	state, err := decodeState(doc.State)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("stripe scenario: begin load: %w", err)
	}
	defer tx.Rollback()
	for _, table := range []string{"objects", "idempotency_keys", "events", "products", "customers"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return fmt.Errorf("stripe scenario: clear %s: %w", table, err)
		}
	}
	for _, row := range state.Customers {
		if err := insertCustomer(ctx, tx, customerFromFixture(row)); err != nil {
			return err
		}
	}
	for _, row := range state.Products {
		if err := insertProduct(ctx, tx, productFromFixture(row)); err != nil {
			return err
		}
	}
	for _, row := range state.Events {
		if err := insertEvent(ctx, tx, eventFromFixture(row)); err != nil {
			return err
		}
	}
	for _, row := range state.Objects {
		var doc map[string]any
		decoder := json.NewDecoder(bytes.NewReader(row.Doc))
		decoder.UseNumber()
		if err := decoder.Decode(&doc); err != nil {
			return fmt.Errorf("stripe scenario: object %s: %w", row.ID, err)
		}
		if err := insertObject(ctx, tx, objectRow{ID: row.ID, Kind: row.Kind, Seq: row.Seq, Created: row.Created, Doc: doc, Content: row.Content}); err != nil {
			return err
		}
	}
	for _, row := range state.Idempotency {
		if err := insertIdempotency(ctx, tx, idempotencyRow{Key: row.Key, Fingerprint: row.Fingerprint, Status: row.Status, Body: row.Body}); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("stripe scenario: commit load: %w", err)
	}
	return nil
}

func (scenarioCodec) Dump(ctx context.Context, db *sql.DB, metadata scenario.Metadata) (scenario.Document, error) {
	customers, err := listCustomersByID(ctx, db)
	if err != nil {
		return scenario.Document{}, err
	}
	products, err := listProductsByID(ctx, db)
	if err != nil {
		return scenario.Document{}, err
	}
	events, err := listEventsByID(ctx, db)
	if err != nil {
		return scenario.Document{}, err
	}
	keys, err := listIdempotency(ctx, db)
	if err != nil {
		return scenario.Document{}, err
	}
	objects, err := listObjects(ctx, db, "", "id")
	if err != nil {
		return scenario.Document{}, err
	}
	state := fixtureState{
		Customers:   make([]fixtureCustomer, 0, len(customers)),
		Products:    make([]fixtureProduct, 0, len(products)),
		Events:      make([]fixtureEvent, 0, len(events)),
		Idempotency: make([]fixtureIdempotency, 0, len(keys)),
	}
	for _, row := range customers {
		state.Customers = append(state.Customers, customerToFixture(row))
	}
	for _, row := range products {
		state.Products = append(state.Products, productToFixture(row))
	}
	for _, row := range events {
		state.Events = append(state.Events, eventToFixture(row))
	}
	for _, row := range keys {
		state.Idempotency = append(state.Idempotency, fixtureIdempotency{Key: row.Key, Fingerprint: row.Fingerprint, Status: row.Status, Body: row.Body})
	}
	for _, row := range objects {
		doc, err := json.Marshal(row.Doc)
		if err != nil {
			return scenario.Document{}, err
		}
		state.Objects = append(state.Objects, fixtureObject{ID: row.ID, Kind: row.Kind, Seq: row.Seq, Created: row.Created, Doc: doc, Content: row.Content})
	}
	raw, err := json.Marshal(state)
	if err != nil {
		return scenario.Document{}, err
	}
	return scenario.Document{
		Contract: scenario.Contract, ContractVersion: 1, ID: metadata.ID,
		Resource: "stripe", ResourceVersion: APIVersion, State: raw,
	}, nil
}

func decodeState(raw json.RawMessage) (fixtureState, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var state fixtureState
	if err := dec.Decode(&state); err != nil {
		return fixtureState{}, fmt.Errorf("stripe scenario: state: %w", err)
	}
	return state, nil
}

func customerFromFixture(row fixtureCustomer) customerRow {
	return customerRow{
		ID: row.ID, Seq: row.Seq, Created: row.Created, Email: row.Email, Name: row.Name,
		Description: row.Description, Metadata: metaOrEmpty(row.Metadata), InvoicePrefix: row.InvoicePrefix,
		Deleted: row.Deleted, Balance: row.Balance, Currency: row.Currency, Delinquent: row.Delinquent,
		TaxExempt: row.TaxExempt, PreferredLocales: sliceOrEmpty(row.PreferredLocales),
	}
}

func customerToFixture(row customerRow) fixtureCustomer {
	return fixtureCustomer{
		ID: row.ID, Seq: row.Seq, Created: row.Created, Email: row.Email, Name: row.Name,
		Description: row.Description, Metadata: metaOrEmpty(row.Metadata), InvoicePrefix: row.InvoicePrefix,
		Deleted: row.Deleted, Balance: row.Balance, Currency: row.Currency, Delinquent: row.Delinquent,
		TaxExempt: row.TaxExempt, PreferredLocales: sliceOrEmpty(row.PreferredLocales),
	}
}

func productFromFixture(row fixtureProduct) productRow {
	return productRow{
		ID: row.ID, Seq: row.Seq, Active: row.Active, Created: row.Created, Updated: row.Updated,
		Name: row.Name, Description: row.Description, Metadata: metaOrEmpty(row.Metadata), URL: row.URL,
		Images: sliceOrEmpty(row.Images), MarketingFeatures: sliceOrEmpty(row.MarketingFeatures),
	}
}

func productToFixture(row productRow) fixtureProduct {
	return fixtureProduct{
		ID: row.ID, Seq: row.Seq, Active: row.Active, Created: row.Created, Updated: row.Updated,
		Name: row.Name, Description: row.Description, Metadata: metaOrEmpty(row.Metadata), URL: row.URL,
		Images: sliceOrEmpty(row.Images), MarketingFeatures: sliceOrEmpty(row.MarketingFeatures),
	}
}

func eventFromFixture(row fixtureEvent) eventRow {
	out := eventRow{
		ID: row.ID, Seq: row.Seq, Type: row.Type, Created: row.Created, APIVersion: row.APIVersion,
		RequestID: row.RequestID, IdempotencyKey: row.IdempotencyKey, DeliverySuccess: row.DeliverySuccess,
		PendingWebhooks: row.PendingWebhooks, DataObject: append(json.RawMessage(nil), row.DataObject...),
	}
	if row.Previous != nil {
		out.Previous = append(json.RawMessage(nil), (*row.Previous)...)
	}
	return out
}

func eventToFixture(row eventRow) fixtureEvent {
	out := fixtureEvent{
		ID: row.ID, Seq: row.Seq, Type: row.Type, Created: row.Created, APIVersion: row.APIVersion,
		RequestID: row.RequestID, IdempotencyKey: row.IdempotencyKey, DeliverySuccess: row.DeliverySuccess,
		PendingWebhooks: row.PendingWebhooks, DataObject: append(json.RawMessage(nil), row.DataObject...),
	}
	if len(row.Previous) > 0 {
		prev := append(json.RawMessage(nil), row.Previous...)
		out.Previous = &prev
	}
	return out
}
